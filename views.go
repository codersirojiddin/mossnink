package main

import (
	"context"
	"database/sql"
	"fmt"
	"log"
	"net/http"
	"strings"
	"sync"
	"time"
)

func countArticle(r *http.Request) bool {
	if r.Method != http.MethodGet || r.PathValue("slug") == "" {
		return false
	}
	for _, field := range []string{"Sec-Purpose", "Purpose", "X-Purpose", "X-Moz"} {
		purpose := strings.ToLower(r.Header.Get(field))
		if strings.Contains(purpose, "prefetch") || strings.Contains(purpose, "prerender") {
			return false
		}
	}
	ua := strings.ToLower(r.UserAgent())
	for _, marker := range []string{"bot", "spider", "crawler", "slurp", "facebookexternalhit", "headlesschrome", "preview", "lighthouse", "uptimerobot"} {
		if strings.Contains(ua, marker) {
			return false
		}
	}
	return true
}

type viewKey struct {
	slug string
	hour int64
}
type counter struct {
	stream       string
	total, saved int64
}
type viewBuffer struct {
	mu     sync.Mutex
	counts map[viewKey]counter
}

func newViewBuffer() *viewBuffer { return &viewBuffer{counts: make(map[viewKey]counter)} }

func (b *viewBuffer) record(slug string, now time.Time) {
	k := viewKey{slug, now.Truncate(time.Hour).Unix()}
	b.mu.Lock()
	defer b.mu.Unlock()
	c := b.counts[k]
	if c.stream == "" {
		c.stream = token()
	}
	c.total++
	b.counts[k] = c
}

type checkpoint struct {
	viewKey
	counter
}

func (b *viewBuffer) pending(now time.Time) []checkpoint {
	b.mu.Lock()
	defer b.mu.Unlock()
	var pending []checkpoint
	for k, c := range b.counts {
		if c.saved < c.total {
			pending = append(pending, checkpoint{k, c})
		} else if k.hour+3600 <= now.Unix() {
			delete(b.counts, k)
		}
	}
	return pending
}

// Write cumulative snapshots. A retry after an ambiguous commit cannot add
// the same reads twice. Each process and recreated counter gets a fresh stream.
func (b *viewBuffer) flush(ctx context.Context, db *sql.DB) error {
	pending := b.pending(time.Now())
	for len(pending) > 0 {
		n := min(len(pending), 200)
		batch := pending[:n]
		pending = pending[n:]
		var stmt strings.Builder
		stmt.WriteString("INSERT INTO blog_views(bucket,slug,stream,views) VALUES ")
		args := make([]any, 0, n*4)
		for i, row := range batch {
			if i > 0 {
				stmt.WriteString(",")
			}
			j := len(args)
			fmt.Fprintf(&stmt, "($%d,$%d,$%d,$%d)", j+1, j+2, j+3, j+4)
			args = append(args, row.hour, row.slug, row.stream, row.total)
		}
		stmt.WriteString(` ON CONFLICT(bucket,slug,stream) DO UPDATE SET views=excluded.views
    WHERE blog_views.views<excluded.views`)
		if _, err := db.ExecContext(ctx, stmt.String(), args...); err != nil {
			return err
		}
		b.mu.Lock()
		for _, row := range batch {
			if current := b.counts[row.viewKey]; current.stream == row.stream {
				current.saved = max(current.saved, row.total)
				b.counts[row.viewKey] = current
			}
		}
		b.mu.Unlock()
	}
	return nil
}

func (a *App) flushViews() {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := a.views.flush(ctx, a.db); err != nil {
		log.Printf("Could not persist view counts: %v", err)
	}
}
