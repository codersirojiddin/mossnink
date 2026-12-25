package main

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/MicahParks/keyfunc/v3"
	"github.com/golang-jwt/jwt/v5"
	"golang.org/x/crypto/bcrypt"
)

type client struct {
	t      *testing.T
	api    http.Handler
	cookie *http.Cookie
	bearer string
}

func (c *client) call(method, path string, data any, status int) []byte {
	c.t.Helper()
	buf, ok := data.([]byte)
	if !ok && data != nil {
		var err error
		buf, err = json.Marshal(data)
		if err != nil {
			c.t.Fatal(err)
		}
	}
	req := httptest.NewRequest(method, "http://localhost"+path, bytes.NewReader(buf))
	req.Header.Set("X-Blog-Request", "1")
	if c.cookie != nil {
		req.AddCookie(c.cookie)
	}
	if c.bearer != "" {
		req.Header.Set("Authorization", "Bearer "+c.bearer)
	}
	res := httptest.NewRecorder()
	c.api.ServeHTTP(res, req)
	if res.Code != status {
		c.t.Fatalf("%s %s expected %d but got %d: %.180s", method, path, status, res.Code, res.Body.String())
	}
	if cookies := res.Result().Cookies(); len(cookies) > 0 {
		c.cookie = cookies[0]
	}
	return res.Body.Bytes()
}
func decode[T any](t *testing.T, b []byte) T {
	t.Helper()
	var v T
	if err := json.Unmarshal(b, &v); err != nil {
		t.Fatal(err)
	}
	return v
}
func blogForTest(t *testing.T, postgres string) *App {
	t.Helper()
	a := &App{local: postgres == "", owner: "owner", ownerFile: filepath.Join(t.TempDir(), "owner.txt"), site: Site{Title: "Test Garden", Author: "Wren"}, templates: loadTemplates()}
	driver, dsn := "sqlite3", "file::memory:?_pragma=foreign_keys(1)"
	if !a.local {
		driver, dsn = "pgx", postgres
		a.site.AuthURL = "https://auth.example.com/db/auth"
	}
	db, err := sql.Open(driver, dsn)
	if err != nil {
		t.Fatal(err)
	}
	a.db = db
	t.Cleanup(func() { db.Close() })
	db.SetMaxOpenConns(1)
	if !a.local {
		schema := "test_" + strings.ToLower(fmt.Sprintf("%x", []byte(token())[:8]))
		if _, err := db.Exec("CREATE SCHEMA " + schema); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if _, err := db.Exec("DROP SCHEMA " + schema + " CASCADE"); err != nil {
				t.Error(err)
			}
		})
		if _, err := db.Exec("SET search_path TO " + schema); err != nil {
			t.Fatal(err)
		}
	}
	if err = a.initStorage(true); err != nil {
		t.Fatal(err)
	}
	if err = a.initStorage(true); err != nil {
		t.Fatal(err)
	}
	return a
}

func TestLocalBlog(t *testing.T) {
	a := blogForTest(t, "")
	server := a.routes()
	reader := client{t: t, api: server}
	owner := client{t: t, api: server}
	reader.call("POST", "/api/posts", Post{}, 401)
	reader.call("POST", "/api/auth/signup", map[string]string{"email": "a@example.test", "password": "short"}, 400)
	login := map[string]string{"email": "a@example.test", "password": "a very long local password"}
	reader.call("POST", "/api/auth/signup", login, 200)
	reader.call("POST", "/api/auth/signup", login, 409)
	if reader.cookie == nil || !reader.cookie.HttpOnly {
		t.Fatal("missing session cookie")
	}
	ownerFile, err := os.ReadFile(a.ownerFile)
	if err != nil {
		t.Fatal(err)
	}
	password := strings.Fields(strings.Split(string(ownerFile), "Password")[1])[0]
	owner.call("POST", "/api/auth/login", map[string]string{"email": "owner@moss.test", "password": password}, 200)
	exercisePublishing(t, owner, reader)
	old := reader.cookie
	reader.call("POST", "/api/auth/logout", nil, 200)
	reader.cookie = old
	if string(reader.call("GET", "/api/me", nil, 200)) != "null\n" {
		t.Fatal("session still active")
	}
	reader.call("POST", "/api/auth/login", login, 200)
}

func TestManagedAuth(t *testing.T) {
	// Exercise JWT verification without a hosted account. Optionally use real Postgres.
	a := blogForTest(t, os.Getenv("BLOG_TEST_POSTGRES"))
	a.local = false
	a.site.AuthURL = "https://auth.example.com/db/auth"
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	jwks := fmt.Sprintf(`{"keys":[{"kty":"OKP","use":"sig","kid":"test","crv":"Ed25519","alg":"EdDSA","x":"%s"}]}`, base64.RawURLEncoding.EncodeToString(pub))
	a.keys, err = keyfunc.NewJWKSetJSON(json.RawMessage(jwks))
	if err != nil {
		t.Fatal(err)
	}
	server := a.routes()
	member := func(id string, exp time.Time) client {
		tok := jwt.NewWithClaims(jwt.SigningMethodEdDSA, jwt.MapClaims{"sub": id, "role": "authenticated", "exp": exp.Unix(), "iss": "https://auth.example.com", "aud": "https://auth.example.com"})
		tok.Header["kid"] = "test"
		bearer, err := tok.SignedString(priv)
		if err != nil {
			t.Fatal(err)
		}
		return client{t: t, api: server, bearer: bearer}
	}
	expired := member("owner", time.Now().Add(-time.Hour))
	expired.call("GET", "/api/studio", nil, 401)
	reader := member("reader", time.Now().Add(time.Hour))
	owner := member("owner", time.Now().Add(time.Hour))
	exercisePublishing(t, owner, reader)

	t.Run("reject mismatched origin and anonymous credentials", func(t *testing.T) {
		for _, changed := range []jwt.MapClaims{
			{"iss": "https://wrong.example.com"}, {"aud": "https://wrong.example.com"},
			{"role": "anonymous"}, {"exp": nil},
		} {
			claims := jwt.MapClaims{"sub": "owner", "role": "authenticated", "exp": time.Now().Add(time.Hour).Unix(), "iss": "https://auth.example.com", "aud": "https://auth.example.com"}
			for k, v := range changed {
				claims[k] = v
			}
			tok := jwt.NewWithClaims(jwt.SigningMethodEdDSA, claims)
			tok.Header["kid"] = "test"
			raw, err := tok.SignedString(priv)
			if err != nil {
				t.Fatal(err)
			}
			bad := client{t: t, api: server, bearer: raw}
			bad.call("GET", "/api/studio", nil, 401)
		}
	})
	t.Run("private one-time setup", func(t *testing.T) {
		a.owner = ""
		a.setupHash, err = bcrypt.GenerateFromPassword([]byte("test-claim-secret"), bcrypt.MinCost)
		if err != nil {
			t.Fatal(err)
		}
		guarded := a.routes()
		claim := func(token, address, origin, secret string, want int) {
			t.Helper()
			data, _ := json.Marshal(map[string]string{"Password": secret})
			req := httptest.NewRequest("POST", "http://localhost:8080/api/setup-owner", bytes.NewReader(data))
			req.RemoteAddr = address
			req.Header.Set("Origin", origin)
			req.Header.Set("Authorization", "Bearer "+token)
			req.Header.Set("X-Blog-Request", "1")
			res := httptest.NewRecorder()
			guarded.ServeHTTP(res, req)
			if res.Code != want {
				t.Fatalf("claim expected %d, got %d", want, res.Code)
			}
		}
		const remote = "192.0.2.2:1200"
		const local = "127.0.0.1:1200"
		const origin = "http://localhost:8080"
		const password = "test-claim-secret"
		claim("", local, origin, password, 401)
		claim(reader.bearer, remote, origin, password, 403)
		claim(reader.bearer, local, "https://foreign.example.org", password, 403)
		claim(reader.bearer, local, origin, "not the password", 403)
		owner.call("GET", "/api/studio", nil, 403)
		claim(owner.bearer, local, origin, password, 200)
		claim(reader.bearer, local, origin, password, 403)
		a.setupHash = nil
		reader.api = a.routes()
		owner.api = a.routes()
		owner.call("GET", "/api/studio", nil, 200)
		reader.call("GET", "/api/studio", nil, 403)
		reader.call("POST", "/api/setup-owner", nil, 404)
	})
}

func exercisePublishing(t *testing.T, owner, reader client) {
	t.Helper()
	guest := client{t: t, api: reader.api}
	for _, url := range []string{"/", "/about", "/archive", "/saved", "/studio", "/posts/the-art-of-slow-mornings", "/posts/postcard-home"} {
		guest.call("GET", url, nil, 200)
	}
	guest.call("GET", "/posts/unknown", nil, 404)
	guest.call("GET", "/api/studio", nil, 401)
	guest.call("GET", "/api/analytics", nil, 401)
	reader.call("GET", "/api/analytics", nil, 403)
	guest.call("POST", "/api/saved/postcard-home", map[string]bool{"Saved": true}, 401)
	reader.call("GET", "/api/studio", nil, 403)
	reader.call("POST", "/api/upload", []byte("test"), 403)
	reader.call("POST", "/api/posts", Post{}, 403)
	profile := Site{Title: "The Library", Author: "Lee", Intro: "On books.", About: "My book journal."}
	reader.call("POST", "/api/profile", profile, 403)
	owner.call("POST", "/api/profile", profile, 200)
	if !bytes.Contains(guest.call("GET", "/about", nil, 200), []byte("My book journal.")) {
		t.Fatal("profile was not saved")
	}
	owner.call("POST", "/api/upload", []byte("test"), 400)
	pic, err := os.ReadFile("static/art/morning-sm.webp")
	if err != nil {
		t.Fatal(err)
	}
	url := decode[string](t, owner.call("POST", "/api/upload", pic, 201))
	if !bytes.Equal(guest.call("GET", url, nil, 200), pic) {
		t.Fatal("stored bytes changed")
	}
	p := Post{Title: "Test update", Body: "## Note\n\nprivatewords\n\n<script>bad()</script>"}
	slug := decode[string](t, owner.call("POST", "/api/posts", p, 200))
	guest.call("GET", "/posts/"+slug, nil, 404)
	if hits := decode[[]any](t, guest.call("GET", "/api/search?q=privatewords", nil, 200)); len(hits) > 0 {
		t.Fatal("draft leaked through search")
	}
	if posts := decode[[]Post](t, owner.call("GET", "/api/studio", nil, 200)); len(posts) != 7 {
		t.Fatalf("got %d posts", len(posts))
	}
	p.Slug, p.Version, p.Published = slug, 1, true
	owner.call("POST", "/api/posts", p, 200)
	owner.call("POST", "/api/posts", p, 409)
	article := string(guest.call("GET", "/posts/"+slug, nil, 200))
	if !strings.Contains(article, "<h2>Note</h2>") || strings.Contains(article, "bad()") || strings.Contains(article, "reader-cover") {
		t.Fatal("text rendering mismatch")
	}
	p.Version, p.Cover, p.Body = 2, url, "![Morning]("+url+")"
	owner.call("POST", "/api/posts", p, 200)
	article = string(guest.call("GET", "/posts/"+slug, nil, 200))
	if strings.Count(article, url) < 2 {
		t.Fatal("missing cover or body image")
	}
	for i := 0; i < 2; i++ {
		reader.call("POST", "/api/saved/"+slug, map[string]bool{"Saved": true}, 200)
	}
	me := decode[User](t, reader.call("GET", "/api/me", nil, 200))
	if me.Owner || len(me.Saved) != 1 || me.Saved[0] != slug {
		t.Fatal("incorrect reader state")
	}
	reader.call("DELETE", "/api/posts/"+slug, p, 403)
	p.Version = 3
	owner.call("DELETE", "/api/posts/"+slug, p, 200)
	if len(decode[User](t, reader.call("GET", "/api/me", nil, 200)).Saved) > 0 {
		t.Fatal("deleted post in bookmarks")
	}
	guest.call("GET", "/posts/"+slug, nil, 404)
}

func TestImport(t *testing.T) {
	src := blogForTest(t, "")
	dst := blogForTest(t, os.Getenv("BLOG_TEST_POSTGRES"))
	if _, err := copyWriting(dst.db, src.db); err == nil {
		t.Fatal("expected nonempty destination to be rejected")
	}
	if _, err := dst.db.Exec("DELETE FROM blog_posts"); err != nil {
		t.Fatal(err)
	}
	if _, err := src.db.Exec("UPDATE blog_posts SET version=2, published=FALSE WHERE slug='postcard-home'"); err != nil {
		t.Fatal(err)
	}
	if _, err := src.db.Exec("INSERT INTO blog_media(id,mime,data) VALUES('id','image/png',$1)", []byte("data")); err != nil {
		t.Fatal(err)
	}
	if _, err := src.db.Exec("INSERT INTO blog_profile(id,title,author,intro,about) VALUES(1,'Notes','R','Intro','Bio')"); err != nil {
		t.Fatal(err)
	}
	if n, err := copyWriting(dst.db, src.db); err != nil || n != 1 {
		t.Fatalf("imported %d posts: %v", n, err)
	}
	posts, err := dst.posts(t.Context(), true)
	if err != nil || len(posts) != 1 || posts[0].Published {
		t.Fatal("draft import failed")
	}
	var title string
	if err := dst.db.QueryRow("SELECT title FROM blog_profile WHERE id=1").Scan(&title); err != nil || title != "Notes" {
		t.Fatal("missing profile")
	}
	var data []byte
	if err := dst.db.QueryRow("SELECT data FROM blog_media WHERE id='id'").Scan(&data); err != nil || string(data) != "data" {
		t.Fatal("missing image")
	}
}
