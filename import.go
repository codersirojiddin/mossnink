package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"os"
)

// Copy writing once. Local logins and bookmarks never become hosted identities.
func copyWriting(dst, src *sql.DB) (int, error) {
	examples, err := os.ReadFile("content/posts.json")
	if err != nil {
		return 0, err
	}
	var samples []Post
	if err = json.Unmarshal(examples, &samples); err != nil {
		return 0, err
	}
	demo := map[string]bool{}
	for _, p := range samples {
		demo[p.Slug] = true
	}

	tx, err := dst.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	var existing int
	err = tx.QueryRow("SELECT (SELECT count(*) FROM blog_posts)+(SELECT count(*) FROM blog_profile)+(SELECT count(*) FROM blog_media)").Scan(&existing)
	if err != nil {
		return 0, err
	}
	if existing > 0 {
		return 0, errors.New("destination blog already has content, import canceled")
	}
	if _, err = tx.Exec("INSERT INTO blog_settings(name) VALUES('local-copy-v1')"); err != nil {
		return 0, err
	}
	posts, err := (&App{db: src}).posts(context.Background(), true)
	if err != nil {
		return 0, err
	}
	count := 0
	for _, p := range posts {
		if demo[p.Slug] && p.Version == 1 {
			continue
		}
		if err = insertPost(tx, p); err != nil {
			return 0, err
		}
		count++
	}
	var profile Site
	err = src.QueryRow("SELECT title,author,intro,about FROM blog_profile WHERE id=1").Scan(&profile.Title, &profile.Author, &profile.Intro, &profile.About)
	if err == nil {
		_, err = tx.Exec("INSERT INTO blog_profile(id,title,author,intro,about) VALUES(1,$1,$2,$3,$4)", profile.Title, profile.Author, profile.Intro, profile.About)
	}
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return 0, err
	}
	rows, err := src.Query("SELECT id,mime,data FROM blog_media")
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	for rows.Next() {
		var id, mime string
		var data []byte
		if err = rows.Scan(&id, &mime, &data); err != nil {
			return 0, err
		}
		if _, err = tx.Exec("INSERT INTO blog_media(id,mime,data) VALUES($1,$2,$3)", id, mime, data); err != nil {
			return 0, err
		}
	}
	if err = rows.Err(); err != nil {
		return 0, err
	}
	return count, tx.Commit()
}
