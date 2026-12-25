package main

import (
	"context"
	"net/http"
	"time"
)

// A sparse series keeps the response small. The browser can switch ranges
// and individual articles without another analytics request.
type activity struct {
	At, Count int64
	Slug      string `json:",omitempty"`
}
type postStats struct{ Views, Saves int64 }
type report struct {
	AsOf, Views, Users, Saves int64
	Posts                     map[string]postStats
	Readership, Signups       []activity
}

func (a *App) readReport(ctx context.Context, now time.Time) (report, error) {
	stats := report{AsOf: now.Unix(), Posts: make(map[string]postStats), Readership: []activity{}, Signups: []activity{}}
	// Pre-existing local preview accounts have no recorded signup time.
	accounts := `SELECT FLOOR(EXTRACT(EPOCH FROM "createdAt"))::bigint AS stamp FROM neon_auth."user"`
	if a.local {
		accounts = `SELECT COALESCE(j.joined,0) AS stamp FROM blog_users u LEFT JOIN blog_joins j ON u.id=j.reader`
	}
	// Last 24 hours by hour, earlier days by UTC date, older counts for totals only.
	query := `WITH accounts AS (` + accounts + `), events(kind,slug,stamp,n) AS (
  SELECT 'view',slug,bucket,views FROM blog_views
  UNION ALL SELECT 'user','',stamp,1 FROM accounts
  UNION ALL SELECT 'save',slug,0,COUNT(*) FROM blog_saved GROUP BY slug
 )
 SELECT kind,slug, CASE
  WHEN stamp>=CAST($1 AS BIGINT) THEN stamp/3600*3600
  WHEN stamp>=CAST($2 AS BIGINT) THEN stamp/86400*86400
  ELSE 0 END AS period,CAST(SUM(n) AS BIGINT)
 FROM events GROUP BY 1,2,3 ORDER BY 3`
	rows, err := a.db.QueryContext(ctx, query, now.Truncate(time.Hour).Add(-23*time.Hour).Unix(), now.Truncate(24*time.Hour).Add(-89*24*time.Hour).Unix())
	if err != nil {
		return stats, err
	}
	defer rows.Close()
	for rows.Next() {
		var row activity
		var kind string
		if err := rows.Scan(&kind, &row.Slug, &row.At, &row.Count); err != nil {
			return stats, err
		}
		if kind == "user" {
			stats.Users += row.Count
			if row.At > 0 {
				stats.Signups = append(stats.Signups, row)
			}
			continue
		}
		p := stats.Posts[row.Slug]
		if kind == "save" {
			p.Saves += row.Count
			stats.Saves += row.Count
		} else {
			stats.Views += row.Count
			p.Views += row.Count
			if row.At > 0 {
				stats.Readership = append(stats.Readership, row)
			}
		}
		stats.Posts[row.Slug] = p
	}
	return stats, rows.Err()
}

func (a *App) analytics(w http.ResponseWriter, r *http.Request, u *User) {
	ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
	defer cancel()
	stats, err := a.readReport(ctx, time.Now())
	if err != nil {
		serverError(w, err)
		return
	}
	send(w, 200, stats)
}
