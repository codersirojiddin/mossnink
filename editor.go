package main

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	_ "golang.org/x/image/webp"
)

func (a *App) saveProfile(w http.ResponseWriter, r *http.Request, u *User) {
	var p Site
	if !readJSON(w, r, &p) {
		return
	}
	for value, limit := range map[*string]int{&p.Title: 32, &p.Author: 32, &p.Intro: 180, &p.About: 16000} {
		*value = strings.TrimSpace(*value)
		if *value == "" || utf8.RuneCountInString(*value) > limit {
			fail(w, 400, "Fill in all four fields and check their lengths.")
			return
		}
	}
	_, err := a.db.ExecContext(r.Context(), `INSERT INTO blog_profile(id,title,author,intro,about) VALUES(1,$1,$2,$3,$4)
		ON CONFLICT(id) DO UPDATE SET title=excluded.title,author=excluded.author,intro=excluded.intro,about=excluded.about`, p.Title, p.Author, p.Intro, p.About)
	if err != nil {
		serverError(w, err)
		return
	}
	a.pages.invalidate()
	send(w, 200, true)
}

func (a *App) dashboard(w http.ResponseWriter, r *http.Request, u *User) {
	posts, err := a.posts(r.Context(), true)
	if err != nil {
		serverError(w, err)
		return
	}
	send(w, 200, posts)
}
func (a *App) preview(w http.ResponseWriter, r *http.Request, u *User) {
	var p Post
	if !readJSON(w, r, &p) {
		return
	}
	send(w, 200, markdown(p.Body))
}

var nonSlug = regexp.MustCompile("[^a-z0-9]+")
var coverPath = regexp.MustCompile("^(/media/[a-zA-Z0-9_-]{32}|/static/art/(morning|train|books)[.]webp)$")

func (a *App) savePost(w http.ResponseWriter, r *http.Request, u *User) {
	var p Post
	if !readJSON(w, r, &p) {
		return
	}
	p.Title = strings.TrimSpace(p.Title)
	p.Topic = strings.TrimSpace(p.Topic)
	p.Summary = strings.TrimSpace(p.Summary)
	p.Body = strings.TrimSpace(p.Body)
	if p.Topic == "" {
		p.Topic = "Journal"
	}
	if p.Title == "" || (p.Published && p.Body == "") {
		fail(w, 400, "Add a title and some writing before publishing.")
		return
	}
	if utf8.RuneCountInString(p.Title) > 150 || utf8.RuneCountInString(p.Topic) > 32 || utf8.RuneCountInString(p.Summary) > 320 || utf8.RuneCountInString(p.Alt) > 250 {
		fail(w, 400, "Shorten the title, topic, description or alt text.")
		return
	}
	if p.Cover != "" && !coverPath.MatchString(p.Cover) {
		fail(w, 400, "Choose an uploaded cover.")
		return
	}
	if p.Cover == "" {
		p.Alt = ""
	}
	tx, err := a.db.BeginTx(r.Context(), nil)
	if err != nil {
		serverError(w, err)
		return
	}
	defer tx.Rollback()
	if p.Slug == "" {
		slug := strings.Trim(nonSlug.ReplaceAllString(strings.ToLower(p.Title), "-"), "-")
		if slug == "" {
			slug = "post"
		}
		p.Slug = slug + "-" + strings.ToLower(token()[:7])
		p.Date, p.Version = time.Now().Unix(), 1
		err = insertPost(tx, p)
	} else {
		var result sql.Result
		result, err = tx.Exec(`UPDATE blog_posts SET title=$1,summary=$2,topic=$3,cover=$4,alt=$5,body=$6,
    posted=CASE WHEN published=FALSE AND $7 THEN $8 ELSE posted END, published=$7,version=version+1
    WHERE slug=$9 AND version=$10`, p.Title, p.Summary, p.Topic, p.Cover, p.Alt, p.Body, p.Published, time.Now().Unix(), p.Slug, p.Version)
		if err == nil {
			if n, _ := result.RowsAffected(); n != 1 {
				fail(w, 409, "This post changed elsewhere. Copy your changes before refreshing.")
				return
			}
		}
	}
	if err != nil {
		serverError(w, err)
		return
	}
	if err = tx.Commit(); err != nil {
		serverError(w, err)
		return
	}
	a.pages.invalidate()
	send(w, 200, p.Slug)
}
func (a *App) deletePost(w http.ResponseWriter, r *http.Request, u *User) {
	var p Post
	if !readJSON(w, r, &p) {
		return
	}
	result, err := a.db.Exec("DELETE FROM blog_posts WHERE slug=$1 AND version=$2", r.PathValue("slug"), p.Version)
	if err != nil {
		serverError(w, err)
		return
	}
	if n, _ := result.RowsAffected(); n != 1 {
		fail(w, 409, "This post has changed. Refresh to try again.")
		return
	}
	a.pages.invalidate()
	send(w, 200, true)
}
func (a *App) upload(w http.ResponseWriter, r *http.Request, u *User) {
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 8<<20))
	if err != nil {
		fail(w, 413, "Please choose an image under 8 MB.")
		return
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	mime := map[string]string{"jpeg": "image/jpeg", "png": "image/png", "gif": "image/gif", "webp": "image/webp"}[format]
	if err != nil || mime == "" || cfg.Width < 1 || cfg.Height < 1 || cfg.Width > 12000 || cfg.Height > 12000 || cfg.Width*cfg.Height > 48000000 {
		fail(w, 400, "Use a JPEG, PNG, GIF or WebP image under 48 megapixels.")
		return
	}
	id := token()
	if _, err = a.db.Exec("INSERT INTO blog_media(id,mime,data) VALUES($1,$2,$3)", id, mime, data); err != nil {
		serverError(w, err)
		return
	}
	send(w, 201, "/media/"+id)
}
func (a *App) media(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	result, err := a.images.get(id, func() (content, error) {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 10*time.Second)
		defer cancel()
		item := content{status: 200}
		err := a.db.QueryRowContext(ctx, "SELECT mime,data FROM blog_media WHERE id=$1", id).Scan(&item.mime, &item.data)
		return item, err
	})
	if errors.Is(err, sql.ErrNoRows) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		serverError(w, err)
		return
	}
	w.Header().Set("Content-Type", result.mime)
	w.Header().Set("Cache-Control", "public,max-age=31536000,immutable")
	w.Write(result.data)
}
