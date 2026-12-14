package app

import (
	"fmt"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"
)

// Redirects for URLs of the Discourse forum the data was imported from.

func (a *App) legacyRoutes(r chi.Router) {
	r.Get("/t/{slug}/{id}", a.legacyTopic)
	r.Get("/t/{slug}/{id}/{n}", a.legacyTopic)
	r.Get("/t/{id}", a.legacyTopic)
	r.Get("/u/{name}", a.legacyUser)
	r.Get("/u/{name}/*", a.legacyUser)
	r.Get("/c/*", a.legacyCategory)
	r.Get("/latest", func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/", http.StatusMovedPermanently) })
}

func (a *App) legacyTopic(w http.ResponseWriter, r *http.Request) {
	idStr, nStr := chi.URLParam(r, "id"), chi.URLParam(r, "n")
	id, err := strconv.ParseInt(idStr, 10, 64)
	if err != nil {
		// /t/{id}/{n} is routed as slug=id, id=n
		if id2, err2 := strconv.ParseInt(chi.URLParam(r, "slug"), 10, 64); err2 == nil && nStr == "" {
			id, nStr, err = id2, idStr, nil
		}
	}
	if err != nil {
		http.NotFound(w, r)
		return
	}
	floor := 0
	if n, err := strconv.Atoi(nStr); err == nil && n > 1 {
		if a.db.QueryRow(r.Context(), `SELECT floor FROM legacy_post_map WHERE topic_id=$1 AND post_number<=$2 ORDER BY post_number DESC LIMIT 1`, id, n).Scan(&floor) != nil {
			floor = 0
		}
	}
	page := 1
	if floor > 0 {
		page = (floor-1)/commentsPerPage + 1
	}
	target := fmt.Sprintf("/post-%d-%d", id, page)
	if floor > 0 {
		target += "#" + strconv.Itoa(floor)
	}
	http.Redirect(w, r, target, http.StatusMovedPermanently)
}

func (a *App) legacyUser(w http.ResponseWriter, r *http.Request) {
	m, err := a.memberByName(r.Context(), chi.URLParam(r, "name"))
	if err != nil || m == nil {
		http.NotFound(w, r)
		return
	}
	http.Redirect(w, r, "/space/"+itoa(m.ID), http.StatusMovedPermanently)
}

// /c/slug, /c/slug/12, /c/parent/slug/12
func (a *App) legacyCategory(w http.ResponseWriter, r *http.Request) {
	parts := splitPath(chi.URLParam(r, "*"))
	for i := len(parts) - 1; i >= 0; i-- {
		var key string
		if a.db.QueryRow(r.Context(), `SELECT key FROM legacy_category_map WHERE slug=$1`, parts[i]).Scan(&key) == nil {
			http.Redirect(w, r, "/categories/"+key, http.StatusMovedPermanently)
			return
		}
	}
	http.Redirect(w, r, "/", http.StatusFound)
}

func splitPath(s string) []string {
	var out []string
	cur := ""
	for _, c := range s {
		if c == '/' {
			if cur != "" {
				out = append(out, cur)
			}
			cur = ""
			continue
		}
		cur += string(c)
	}
	if cur != "" {
		out = append(out, cur)
	}
	return out
}
