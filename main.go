package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"flag"
	"fmt"
	"html/template"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/MicahParks/keyfunc/v3"
	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/joho/godotenv"
	_ "github.com/ncruces/go-sqlite3/driver"
)

type Site struct {
	Title, Author, Intro, AuthURL, About string
}
type App struct {
	db            *sql.DB
	site          Site
	local         bool
	owner         string
	ownerFile     string
	setupHash     []byte
	keys          keyfunc.Keyfunc
	templates     *template.Template
	views         *viewBuffer
	pages, images *contentCache
}

func env(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}
func main() {
	importLocal := flag.Bool("import-local", false, "Copy local writing to an empty Postgres blog and exit")
	flag.Parse()
	if err := godotenv.Load(); err != nil && !os.IsNotExist(err) {
		log.Fatal("Check the formatting in .env")
	}
	dsn := os.Getenv("DATABASE_URL")
	site := Site{
		Title:   env("BLOG_TITLE", "Moss & Ink"),
		Author:  env("AUTHOR", "Rowan"),
		Intro:   env("INTRO", "I write about slow living, good books, and the little things I notice along the way."),
		AuthURL: strings.TrimRight(os.Getenv("NEON_AUTH_URL"), "/"),
	}
	app := &App{local: dsn == "", owner: os.Getenv("OWNER_ID"), site: site}
	driver, host := "pgx", os.Getenv("HOST")
	if app.local {
		if *importLocal {
			log.Fatal("Set DATABASE_URL and NEON_AUTH_URL before importing local content.")
		}
		if site.AuthURL != "" {
			log.Fatal("Set DATABASE_URL when enabling Neon Auth")
		}
		if err := os.MkdirAll(".local", 0700); err != nil {
			log.Fatal(err)
		}
		driver, dsn, host = "sqlite3", "file:.local/blog.db?_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)", "127.0.0.1"
		app.owner = "local-owner"
		app.ownerFile = ".local/owner.txt"
	} else {
		auth, err := url.Parse(site.AuthURL)
		if err != nil || auth.Scheme != "https" || auth.Host == "" || auth.RawQuery != "" || auth.Fragment != "" || auth.User != nil {
			log.Fatal("Set NEON_AUTH_URL to your project's HTTPS Better Auth URL")
		}
		keys, err := keyfunc.NewDefault([]string{env("NEON_AUTH_JWKS_URL", site.AuthURL+"/.well-known/jwks.json")})
		if err != nil {
			log.Fatal("Could not initialize Neon Auth signing keys. Check NEON_AUTH_URL and NEON_AUTH_JWKS_URL.")
		}
		app.keys = keys
		if env("ENABLE_OWNER_SETUP", "false") == "true" && host != "127.0.0.1" {
			log.Fatal("Owner setup requires HOST=127.0.0.1")
		}
	}
	db, err := sql.Open(driver, dsn)
	if err != nil {
		log.Fatal("Check database connection settings")
	}
	defer db.Close()
	app.db = db
	db.SetMaxOpenConns(6)
	if app.local {
		db.SetMaxOpenConns(1)
	}
	if err = db.Ping(); err != nil {
		log.Fatal("Database unavailable. Check connection settings, network access and TLS.")
	}
	// Keep application traffic on the pooler. Use a direct session for schema changes.
	migration := *app
	if !app.local {
		if parsed, e := url.Parse(dsn); e == nil && strings.HasSuffix(parsed.Hostname(), ".neon.tech") && strings.Contains(parsed.Host, "-pooler.") {
			parsed.Host = strings.Replace(parsed.Host, "-pooler.", ".", 1)
			migration.db, err = sql.Open(driver, parsed.String())
			if err != nil {
				log.Fatal("Check direct database connection settings")
			}
		}
	}
	err = migration.initStorage(!*importLocal && env("SEED_POSTS", fmt.Sprint(app.local)) == "true")
	if migration.db != db {
		migration.db.Close()
	}
	if err != nil {
		log.Fatal(err)
	}
	if *importLocal {
		src, err := sql.Open("sqlite3", "file:.local/blog.db?mode=ro")
		if err != nil {
			log.Fatal(err)
		}
		defer src.Close()
		count, err := copyWriting(db, src)
		if err != nil {
			log.Fatal(err)
		}
		log.Printf("Copied %d posts, uploads and saved blog settings. Local data is unchanged.", count)
		return
	}
	if !app.local && app.owner == "" && env("ENABLE_OWNER_SETUP", "false") == "true" {
		var claimed bool
		if err := db.QueryRow("SELECT EXISTS(SELECT 1 FROM blog_owner WHERE id=1)").Scan(&claimed); err != nil {
			log.Fatal("Could not check the blog owner")
		}
		if !claimed {
			src, err := sql.Open("sqlite3", "file:.local/blog.db?mode=ro")
			if err != nil {
				log.Fatal("Local editor credentials unavailable")
			}
			err = src.QueryRow("SELECT password FROM blog_users WHERE id='local-owner'").Scan(&app.setupHash)
			src.Close()
			if err != nil {
				log.Fatal("Could not read local editor credentials for one-time setup")
			}
		}
	}
	app.templates = loadTemplates()
	port := env("PORT", "8080")
	srv := &http.Server{Addr: net.JoinHostPort(host, port), Handler: app.routes(), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 45 * time.Second, WriteTimeout: 60 * time.Second, IdleTimeout: 90 * time.Second}
	log.Printf("Blog ready on %s using %s", srv.Addr, driver)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	done := make(chan error, 1)
	go func() { done <- srv.ListenAndServe() }()
	tick := time.NewTicker(30 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-tick.C:
			app.flushViews()
		case err := <-done:
			app.flushViews()
			log.Fatal(err)
		case <-ctx.Done():
			drain, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			if err := srv.Shutdown(drain); err != nil {
				log.Print(err)
			}
			cancel()
			app.flushViews()
			return
		}
	}
}

func (a *App) routes() http.Handler {
	if a.views == nil {
		a.views = newViewBuffer()
		a.pages = newContentCache(16<<20, time.Minute)
		a.images = newContentCache(48<<20, time.Hour)
	}
	authOrigin := ""
	if u, err := url.Parse(a.site.AuthURL); err == nil && u.Scheme == "https" {
		authOrigin = " https://" + u.Host
	}
	mux := http.NewServeMux()
	mux.Handle("GET /static/", http.StripPrefix("/static", http.FileServer(http.Dir("static"))))
	for _, path := range []string{"/{$}", "/archive", "/saved", "/about", "/studio", "/posts/{slug}", "/auth/callback"} {
		mux.HandleFunc("GET "+path, a.page)
	}
	mux.HandleFunc("GET /media/{id}", a.media)
	mux.HandleFunc("GET /api/search", a.search)
	mux.HandleFunc("GET /api/me", a.me)
	if a.local {
		mux.HandleFunc("POST /api/auth/{action}", a.emailAuth)
	} else if len(a.setupHash) > 0 && a.owner == "" {
		mux.HandleFunc("POST /api/setup-owner", a.protect(false, a.setupOwner))
	}
	mux.HandleFunc("POST /api/saved/{slug}", a.protect(false, a.saveBookmark))
	mux.HandleFunc("GET /api/studio", a.protect(true, a.dashboard))
	mux.HandleFunc("GET /api/analytics", a.protect(true, a.analytics))
	mux.HandleFunc("POST /api/profile", a.protect(true, a.saveProfile))
	mux.HandleFunc("POST /api/posts", a.protect(true, a.savePost))
	mux.HandleFunc("DELETE /api/posts/{slug}", a.protect(true, a.deletePost))
	mux.HandleFunc("POST /api/upload", a.protect(true, a.upload))
	mux.HandleFunc("POST /api/preview", a.protect(true, a.preview))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if a.local || len(a.setupHash) > 0 {
			h := (&url.URL{Host: r.Host}).Hostname()
			if h != "localhost" && h != "127.0.0.1" && h != "::1" {
				http.Error(w, "Local access only", 403)
				return
			}
		}
		if strings.HasPrefix(r.URL.Path, "/api/") {
			w.Header().Set("Cache-Control", "no-store")
			if r.Method != "GET" && r.Header.Get("X-Blog-Request") != "1" {
				fail(w, 403, "Invalid request.")
				return
			}
		}
		w.Header().Set("Content-Security-Policy", "default-src 'self'; object-src 'none'; base-uri 'none'; frame-ancestors 'none'; form-action 'self'; img-src 'self' https: blob:; connect-src 'self'"+authOrigin)
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "strict-origin-when-cross-origin")
		mux.ServeHTTP(w, r)
	})
}
func send(w http.ResponseWriter, status int, data any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(data)
}
func fail(w http.ResponseWriter, status int, message string) {
	send(w, status, map[string]string{"error": message})
}
func serverError(w http.ResponseWriter, err error) {
	log.Print(err)
	fail(w, 500, "Couldn’t complete that request. Please try again.")
}
func readJSON(w http.ResponseWriter, r *http.Request, dst any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 1024*1024)
	if err := json.NewDecoder(r.Body).Decode(dst); err != nil {
		fail(w, 400, "Check the form and try again.")
		return false
	}
	return true
}
