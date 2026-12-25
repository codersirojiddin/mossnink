package main

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"
)

type Post struct {
	Slug, Title, Summary, Topic, Cover, Alt, Body string
	Published                                     bool
	Date                                          int64
	Version                                       int64
}

func (p Post) Day() string  { return time.Unix(p.Date, 0).UTC().Format("Jan 2, 2006") }
func (p Post) ISO() string  { return time.Unix(p.Date, 0).UTC().Format(time.DateOnly) }
func (p Post) Year() string { return time.Unix(p.Date, 0).UTC().Format("2006") }
func (p Post) Minutes() int { return max(1, (len(strings.Fields(p.Body))+199)/200) }
func (p Post) Thumb() string {
	if strings.HasPrefix(p.Cover, "/static/art/") {
		return strings.TrimSuffix(p.Cover, ".webp") + "-sm.webp"
	}
	return p.Cover
}
func (p Post) Shade() string {
	switch p.Topic {
	case "Travel":
		return "blue"
	case "Books":
		return "amber"
	case "Creativity":
		return "russet"
	default:
		return "sage"
	}
}

func token() string {
	b := make([]byte, 24)
	rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

func (a *App) initStorage(seed bool) error {
	stmts := []string{
		`CREATE TABLE IF NOT EXISTS blog_posts (
 slug TEXT PRIMARY KEY, title TEXT NOT NULL, summary TEXT NOT NULL,
 topic TEXT NOT NULL, cover TEXT NOT NULL, alt TEXT NOT NULL, body TEXT NOT NULL,
 published BOOLEAN NOT NULL, posted BIGINT NOT NULL, version BIGINT NOT NULL)`,
		`CREATE TABLE IF NOT EXISTS blog_media (id TEXT PRIMARY KEY, mime TEXT NOT NULL, data BYTEA NOT NULL)`,
		`CREATE TABLE IF NOT EXISTS blog_saved (reader TEXT NOT NULL, slug TEXT NOT NULL REFERENCES blog_posts(slug) ON DELETE CASCADE, PRIMARY KEY(reader,slug))`,
		`CREATE TABLE IF NOT EXISTS blog_settings (name TEXT PRIMARY KEY)`,
		`CREATE TABLE IF NOT EXISTS blog_profile (id INTEGER PRIMARY KEY, title TEXT NOT NULL, author TEXT NOT NULL, intro TEXT NOT NULL, about TEXT NOT NULL)`,
		`CREATE TABLE IF NOT EXISTS blog_owner (id INTEGER PRIMARY KEY CHECK (id=1), subject TEXT NOT NULL)`,
		`CREATE TABLE IF NOT EXISTS blog_views (
			bucket BIGINT NOT NULL, slug TEXT NOT NULL, stream TEXT NOT NULL,
			views BIGINT NOT NULL CHECK(views>0), PRIMARY KEY(bucket,slug,stream))`,
	}
	if a.local {
		stmts = append(stmts, `CREATE TABLE IF NOT EXISTS blog_users (id TEXT PRIMARY KEY, email TEXT NOT NULL UNIQUE, password BYTEA NOT NULL)`,
			`CREATE TABLE IF NOT EXISTS blog_joins (reader TEXT PRIMARY KEY REFERENCES blog_users(id) ON DELETE CASCADE, joined BIGINT NOT NULL)`,
			`CREATE TRIGGER IF NOT EXISTS record_signup AFTER INSERT ON blog_users
			 BEGIN INSERT INTO blog_joins VALUES(NEW.id,unixepoch()); END`,
			`CREATE TABLE IF NOT EXISTS blog_sessions (hash TEXT PRIMARY KEY, reader TEXT NOT NULL REFERENCES blog_users(id), expires BIGINT NOT NULL)`)
	} else {
		// All access goes through Go using the table owner. Deny direct access
		// to unprivileged roles if a Data API is enabled on the same branch.
		for _, table := range []string{"blog_posts", "blog_media", "blog_saved", "blog_settings", "blog_profile", "blog_owner", "blog_views"} {
			stmts = append(stmts, "ALTER TABLE "+table+" ENABLE ROW LEVEL SECURITY")
		}
	}
	tx, err := a.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, s := range stmts {
		if _, err = tx.Exec(s); err != nil {
			return err
		}
	}
	if a.local {
		if err := a.initOwner(tx); err != nil {
			return err
		}
	}
	if seed {
		res, err := tx.Exec("INSERT INTO blog_settings(name) VALUES('examples-v1') ON CONFLICT DO NOTHING")
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 1 {
			data, err := os.ReadFile("content/posts.json")
			if err != nil {
				return err
			}
			var examples []struct {
				Post
				PublishedOn string
			}
			if err = json.Unmarshal(data, &examples); err != nil {
				return err
			}
			for _, ex := range examples {
				body, err := os.ReadFile("content/" + ex.Slug + ".md")
				if err != nil {
					return err
				}
				d, err := time.Parse(time.DateOnly, ex.PublishedOn)
				if err != nil {
					return err
				}
				ex.Date, ex.Published, ex.Body, ex.Version = d.Unix(), true, string(body), 1
				if err = insertPost(tx, ex.Post); err != nil {
					return err
				}
			}
		}
	}
	return tx.Commit()
}

const fields = "slug,title,summary,topic,cover,alt,body,published,posted,version"

func insertPost(tx *sql.Tx, p Post) error {
	_, err := tx.Exec("INSERT INTO blog_posts ("+fields+") VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)", p.Slug, p.Title, p.Summary, p.Topic, p.Cover, p.Alt, p.Body, p.Published, p.Date, p.Version)
	return err
}
func (a *App) posts(ctx context.Context, includeDrafts bool) ([]Post, error) {
	query := "SELECT " + fields + " FROM blog_posts"
	if !includeDrafts {
		query += " WHERE published=TRUE"
	}
	rows, err := a.db.QueryContext(ctx, query+" ORDER BY posted DESC, slug")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	posts := []Post{}
	for rows.Next() {
		var p Post
		if err := rows.Scan(&p.Slug, &p.Title, &p.Summary, &p.Topic, &p.Cover, &p.Alt, &p.Body, &p.Published, &p.Date, &p.Version); err != nil {
			return nil, fmt.Errorf("read post: %w", err)
		}
		posts = append(posts, p)
	}
	return posts, rows.Err()
}
