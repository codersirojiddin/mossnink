package main

import (
	"bytes"
	"context"
	"database/sql"
	"html"
	"html/template"
	"net/http"
	"os"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/yuin/goldmark"
)

type Page struct {
	Site                     Site
	Kind, Title, Description string
	Year                     int
	Posts                    []Post
	Post                     Post
	Topics                   []string
	Body                     template.HTML
}

func loadTemplates() *template.Template {
	return template.Must(template.ParseGlob("templates/*.html"))
}
func markdown(source string) template.HTML {
	var b bytes.Buffer
	// Goldmark's default renderer omits raw HTML and unsafe link protocols.
	if err := goldmark.Convert([]byte(source), &b); err != nil {
		return ""
	}
	return template.HTML(b.String())
}

var renderedTags = regexp.MustCompile(`<[^>]*>`)

func autoSummary(body string) string {
	plain := html.UnescapeString(renderedTags.ReplaceAllString(string(markdown(body)), " "))
	excerpt := []rune(strings.Join(strings.Fields(plain), " "))
	if len(excerpt) > 135 {
		excerpt = append(excerpt[:135], '…')
	}
	return string(excerpt)
}

func (a *App) page(w http.ResponseWriter, r *http.Request) {
	result, err := a.pages.get(r.URL.Path, func() (content, error) {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 10*time.Second)
		defer cancel()
		return a.renderPage(r.WithContext(ctx))
	})
	if err != nil {
		serverError(w, err)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(result.status)
	if _, err = w.Write(result.data); err == nil && result.status == 200 && countArticle(r) {
		a.views.record(r.PathValue("slug"), time.Now())
	}
}

func (a *App) renderPage(r *http.Request) (content, error) {
	k := strings.Trim(r.URL.Path, "/")
	if k == "auth/callback" {
		k = ""
	}
	site := a.site
	err := a.db.QueryRowContext(r.Context(), "SELECT title,author,intro,about FROM blog_profile WHERE id=1").Scan(&site.Title, &site.Author, &site.Intro, &site.About)
	if err != nil && err != sql.ErrNoRows {
		return content{}, err
	}
	if site.About == "" && (k == "studio" || k == "about") {
		source, err := os.ReadFile("content/about.md")
		if err != nil {
			return content{}, err
		}
		site.About = string(source)
	}
	page := Page{Kind: k, Site: site, Description: site.Intro, Year: time.Now().Year()}
	status := 200
	if k != "about" && k != "studio" {
		posts, err := a.posts(r.Context(), false)
		if err != nil {
			return content{}, err
		}
		for i := range posts {
			p := &posts[i]
			if p.Summary == "" {
				p.Summary = autoSummary(p.Body)
			}
			if !slices.Contains(page.Topics, p.Topic) {
				page.Topics = append(page.Topics, p.Topic)
			}
		}
		page.Posts = posts
	}
	switch k {
	case "":
		page.Kind = "home"
	case "archive":
		page.Title = "Archive"
	case "saved":
		page.Title = "Saved posts"
	case "studio":
		page.Title = "Dashboard"
	case "about":
		page.Title = "About"
		page.Body = markdown(site.About)
	default:
		page.Kind, page.Title, status = "missing", "Post not found", 404
		for _, p := range page.Posts {
			if p.Slug == r.PathValue("slug") {
				page.Kind, page.Title, page.Description, status = "article", p.Title, p.Summary, 200
				page.Post, page.Body = p, markdown(p.Body)
				break
			}
		}
	}
	var out bytes.Buffer
	if err := a.templates.ExecuteTemplate(&out, "layout", &page); err != nil {
		return content{}, err
	}
	return content{status: status, data: out.Bytes()}, nil
}
func (a *App) search(w http.ResponseWriter, r *http.Request) {
	q := strings.TrimSpace(strings.ToLower(r.URL.Query().Get("q")))
	posts, err := a.posts(r.Context(), false)
	if err != nil {
		serverError(w, err)
		return
	}
	type result struct{ Title, Slug, Topic, Day string }
	hits := []result{}
	for _, p := range posts {
		if strings.Contains(strings.ToLower(p.Title+" "+p.Topic+" "+p.Summary+" "+p.Body), q) {
			hits = append(hits, result{p.Title, p.Slug, p.Topic, p.Day()})
		}
	}
	send(w, 200, hits)
}
