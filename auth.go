package main

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"net"
	"net/http"
	"net/mail"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"golang.org/x/crypto/bcrypt"
)

type User struct {
	ID       string `json:"-"`
	Email    string
	Owner    bool
	CanSetup bool
	Saved    []string
}

// Only used for the loopback preview. Production delegates every login to Neon.
func (a *App) initOwner(tx *sql.Tx) error {
	var id string
	err := tx.QueryRow("SELECT id FROM blog_users WHERE id=$1", a.owner).Scan(&id)
	if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	password := token()
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return err
	}
	if _, err = tx.Exec("INSERT INTO blog_users(id,email,password) VALUES($1,$2,$3)", a.owner, "owner@moss.test", hash); err != nil {
		return err
	}
	return os.WriteFile(a.ownerFile, []byte("Local editor for http://localhost:"+env("PORT", "8080")+"/studio\n\nEmail     owner@moss.test\nPassword  "+password+"\n\nKeep this file private. These credentials only work on this computer.\n"), 0600)
}
func digest(s string) string { sum := sha256.Sum256([]byte(s)); return hex.EncodeToString(sum[:]) }
func (a *App) emailAuth(w http.ResponseWriter, r *http.Request) {
	action := r.PathValue("action")
	cookie := &http.Cookie{Name: "blog_session", HttpOnly: true, Path: "/", SameSite: http.SameSiteLaxMode, MaxAge: 30 * 86400}
	if action == "logout" {
		if c, err := r.Cookie(cookie.Name); err == nil {
			if _, err = a.db.Exec("DELETE FROM blog_sessions WHERE hash=$1", digest(c.Value)); err != nil {
				serverError(w, err)
				return
			}
		}
		cookie.MaxAge = -1
		http.SetCookie(w, cookie)
		send(w, 200, nil)
		return
	}
	var data struct{ Email, Password string }
	if !readJSON(w, r, &data) {
		return
	}
	email := strings.ToLower(strings.TrimSpace(data.Email))
	addr, err := mail.ParseAddress(email)
	if err != nil || addr.Address != email || len(email) > 254 {
		fail(w, 400, "Enter a valid email address.")
		return
	}
	if len(data.Password) < 8 || len(data.Password) > 72 {
		fail(w, 400, "Use 8 to 72 bytes for your password.")
		return
	}
	var id string
	switch action {
	case "signup":
		hash, err := bcrypt.GenerateFromPassword([]byte(data.Password), bcrypt.DefaultCost)
		if err != nil {
			serverError(w, err)
			return
		}
		id = token()
		result, err := a.db.Exec("INSERT INTO blog_users(id,email,password) VALUES($1,$2,$3) ON CONFLICT DO NOTHING", id, email, hash)
		if err != nil {
			serverError(w, err)
			return
		}
		if n, _ := result.RowsAffected(); n != 1 {
			fail(w, 409, "That email is already registered. Try signing in.")
			return
		}
	case "login":
		var hash []byte
		err = a.db.QueryRow("SELECT id,password FROM blog_users WHERE email=$1", email).Scan(&id, &hash)
		if err != nil || bcrypt.CompareHashAndPassword(hash, []byte(data.Password)) != nil {
			fail(w, 401, "The email or password doesn’t match.")
			return
		}
	default:
		fail(w, 404, "Unknown action.")
		return
	}
	cookie.Value = token()
	now := time.Now().Unix()
	a.db.Exec("DELETE FROM blog_sessions WHERE expires<=$1", now)
	if _, err = a.db.Exec("INSERT INTO blog_sessions(hash,reader,expires) VALUES($1,$2,$3)", digest(cookie.Value), id, now+int64(cookie.MaxAge)); err != nil {
		serverError(w, err)
		return
	}
	http.SetCookie(w, cookie)
	send(w, 200, true)
}
func (a *App) identity(r *http.Request) (*User, error) {
	u := &User{Saved: []string{}}
	if a.local {
		c, err := r.Cookie("blog_session")
		if err != nil {
			return nil, nil
		}
		err = a.db.QueryRowContext(r.Context(), `SELECT u.id,u.email FROM blog_sessions s JOIN blog_users u ON u.id=s.reader WHERE s.hash=$1 AND s.expires>$2`, digest(c.Value), time.Now().Unix()).Scan(&u.ID, &u.Email)
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
	} else {
		raw, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if !ok || len(raw) > 16384 {
			return nil, nil
		}
		var claims struct {
			jwt.RegisteredClaims
			Email string `json:"email"`
			Role  string `json:"role"`
		}
		// Trust only this branch's key set. The Neon SDK supplies a short-lived JWT.
		issuer, err := url.Parse(a.site.AuthURL)
		if err != nil || issuer.Scheme != "https" || issuer.Host == "" {
			return nil, nil
		}
		origin := "https://" + issuer.Host
		t, err := jwt.ParseWithClaims(raw, &claims, a.keys.Keyfunc,
			jwt.WithExpirationRequired(), jwt.WithIssuer(origin), jwt.WithAudience(origin), jwt.WithIssuedAt(),
			jwt.WithLeeway(5*time.Second), jwt.WithValidMethods([]string{"EdDSA"}))
		if err != nil || !t.Valid || claims.Subject == "" || claims.Role != "authenticated" {
			return nil, nil
		}
		u.ID, u.Email = claims.Subject, claims.Email
	}
	owner := a.owner
	if !a.local && owner == "" {
		err := a.db.QueryRowContext(r.Context(), "SELECT subject FROM blog_owner WHERE id=1").Scan(&owner)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return nil, err
		}
		u.CanSetup = owner == "" && len(a.setupHash) > 0 && localSetupRequest(r)
	}
	u.Owner = owner != "" && owner == u.ID
	return u, nil
}

func localSetupRequest(r *http.Request) bool {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil || !net.ParseIP(host).IsLoopback() {
		return false
	}
	if r.Header.Get("Forwarded") != "" || r.Header.Get("X-Forwarded-For") != "" || r.Header.Get("X-Forwarded-Host") != "" {
		return false
	}
	h := (&url.URL{Host: r.Host}).Hostname()
	return (h == "localhost" || h == "127.0.0.1") && (r.Method == "GET" || r.Header.Get("Origin") == "http://"+r.Host)
}

// Prove possession of the pre-existing local editor password once, then
// identify the publisher only by Neon's immutable subject.
func (a *App) setupOwner(w http.ResponseWriter, r *http.Request, u *User) {
	if !u.CanSetup {
		fail(w, 403, "Owner setup is unavailable.")
		return
	}
	var body struct{ Password string }
	if !readJSON(w, r, &body) {
		return
	}
	if bcrypt.CompareHashAndPassword(a.setupHash, []byte(body.Password)) != nil {
		fail(w, 403, "Check the password in .local/owner.txt and try again.")
		return
	}
	res, err := a.db.ExecContext(r.Context(), "INSERT INTO blog_owner(id,subject) VALUES(1,$1) ON CONFLICT DO NOTHING", u.ID)
	if err != nil {
		serverError(w, err)
		return
	}
	if n, _ := res.RowsAffected(); n != 1 {
		fail(w, 409, "An owner has already been set.")
		return
	}
	send(w, 200, true)
}

type privateHandler func(http.ResponseWriter, *http.Request, *User)

func (a *App) protect(owner bool, h privateHandler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		u, err := a.identity(r)
		if err != nil {
			serverError(w, err)
			return
		}
		if u == nil {
			fail(w, 401, "Sign in to continue.")
			return
		}
		if owner && !u.Owner {
			fail(w, 403, "Only the blog owner has access.")
			return
		}
		h(w, r, u)
	}
}
func (a *App) me(w http.ResponseWriter, r *http.Request) {
	u, err := a.identity(r)
	if err != nil {
		serverError(w, err)
		return
	}
	if u == nil {
		send(w, 200, nil)
		return
	}
	rows, err := a.db.QueryContext(r.Context(), `SELECT s.slug FROM blog_saved s JOIN blog_posts p ON s.slug=p.slug WHERE s.reader=$1 AND p.published=TRUE`, u.ID)
	if err != nil {
		serverError(w, err)
		return
	}
	defer rows.Close()
	for rows.Next() {
		var slug string
		if err = rows.Scan(&slug); err != nil {
			serverError(w, err)
			return
		}
		u.Saved = append(u.Saved, slug)
	}
	if err = rows.Err(); err != nil {
		serverError(w, err)
		return
	}
	send(w, 200, u)
}
func (a *App) saveBookmark(w http.ResponseWriter, r *http.Request, u *User) {
	var body struct{ Saved bool }
	if !readJSON(w, r, &body) {
		return
	}
	query := "DELETE FROM blog_saved WHERE reader=$1 AND slug=$2"
	if body.Saved {
		query = `INSERT INTO blog_saved(reader,slug) SELECT $1,slug FROM blog_posts WHERE slug=$2 AND published=TRUE ON CONFLICT DO NOTHING`
	}
	if _, err := a.db.Exec(query, u.ID, r.PathValue("slug")); err != nil {
		serverError(w, err)
		return
	}
	send(w, 200, true)
}
