package main

import (
	"context"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestViewBatching(t *testing.T) {
	a := blogForTest(t, os.Getenv("BLOG_TEST_POSTGRES"))
	now := time.Now().Truncate(time.Hour)
	b := newViewBuffer()
	var wg sync.WaitGroup
	for range 10 {
		wg.Go(func() {
			for range 100_000 {
				b.record("postcard-home", now)
			}
		})
	}
	wg.Wait()
	rows := b.pending(now)
	if len(rows) != 1 || rows[0].total != 1_000_000 {
		t.Fatalf("unexpected checkpoint %v", rows)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := b.flush(ctx, a.db); err == nil {
		t.Fatal("expected interrupted write")
	}
	flush := func(b *viewBuffer) {
		t.Helper()
		if err := b.flush(t.Context(), a.db); err != nil {
			t.Fatal(err)
		}
	}
	flush(b)
	if len(b.pending(now)) != 0 {
		t.Fatal("unnecessary repeat write")
	}
	// Replay the same snapshot as if Postgres committed but the response was lost.
	replay := newViewBuffer()
	replay.counts[rows[0].viewKey] = rows[0].counter
	b.record("postcard-home", now)
	flush(b)
	flush(replay)
	check := func(wantRows, wantTotal int) {
		t.Helper()
		var n, total int
		if err := a.db.QueryRow("SELECT COUNT(*),SUM(views) FROM blog_views").Scan(&n, &total); err != nil {
			t.Fatal(err)
		}
		if n != wantRows || total != wantTotal {
			t.Fatalf("rows %d, total %d", n, total)
		}
	}
	check(1, 1_000_001)
	other := newViewBuffer()
	other.record("postcard-home", now)
	other.record("postcard-home", now.Add(-time.Hour))
	other.record("a-second-post", now)
	flush(other)
	check(4, 1_000_004)
	t.Log("1,000,000 concurrent counter increments coalesced into one initial database row")
}

func TestArticleMetrics(t *testing.T) {
	a := blogForTest(t, "")
	h := a.routes()
	guest := client{t: t, api: h}
	path := "/posts/postcard-home"
	for _, header := range []string{"Purpose", "Sec-Purpose", "User-Agent"} {
		req := httptest.NewRequest("GET", "http://localhost"+path, nil)
		req.Header.Set(header, "prefetch")
		if header == "User-Agent" {
			req.Header.Set(header, "Googlebot")
		}
		h.ServeHTTP(httptest.NewRecorder(), req)
	}
	guest.call("HEAD", path, nil, 200)
	guest.call("GET", "/", nil, 200)
	guest.call("GET", "/posts/no-such-post", nil, 404)
	guest.call("GET", path, nil, 200)
	guest.call("GET", path, nil, 200)
	before, err := a.readReport(t.Context(), time.Now())
	if err != nil || before.Views != 0 {
		t.Fatalf("premature write %v", err)
	}
	guest.call("POST", "/api/auth/signup", map[string]string{"email": "reader@example.test", "password": "abcdefghijk"}, 200)
	guest.call("POST", "/api/saved/postcard-home", map[string]bool{"Saved": true}, 200)
	ownerFile, err := os.ReadFile(a.ownerFile)
	if err != nil {
		t.Fatal(err)
	}
	owner := client{t: t, api: h}
	owner.call("POST", "/api/auth/login", map[string]string{"email": "owner@moss.test", "password": strings.Fields(strings.Split(string(ownerFile), "Password")[1])[0]}, 200)
	a.views.record("old", time.Now().Add(-91*24*time.Hour))
	a.views.record("recent", time.Now().Add(-48*time.Hour))
	if err = a.views.flush(t.Context(), a.db); err != nil {
		t.Fatal(err)
	}
	raw := owner.call("GET", "/api/analytics", nil, 200)
	stats := decode[report](t, raw)
	if strings.Contains(string(raw), "@") || stats.Users != 2 || stats.Saves != 1 || stats.Views != 4 || stats.Posts["postcard-home"] != (postStats{Views: 2, Saves: 1}) || len(stats.Signups) == 0 || len(stats.Readership) < 2 || stats.Readership[0].Slug != "recent" || stats.Readership[0].At%86400 != 0 {
		t.Fatalf("unexpected report %s", raw)
	}
}
