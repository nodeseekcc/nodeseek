package app

import (
	"encoding/xml"
	"fmt"
	"html/template"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
)

func (a *App) serverError(w http.ResponseWriter, err error) {
	log.Printf("error: %v", err)
	http.Error(w, "Internal Server Error", 500)
}

func (a *App) pageNewDiscussion(w http.ResponseWriter, r *http.Request) {
	if currentUser(r) == nil {
		writeJSONStatus(w, 500, obj{"message": "USER NOT FOUND", "status": 404, "success": false})
		return
	}
	p := a.newPage(r, "new-discussion", a.cfg.SiteName)
	p.L.Body = true
	p.L.EditorModules, p.L.Stardust, p.L.Vote = true, true, true
	a.renderPage(w, r, "new_discussion", p)
}

// pageMounted: single-column pages whose content is a Vue app mounted at
// one of the frame slots.
func (a *App) pageMounted(pageType, title, mountID, script string, slot int, noindex, _ bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		p := a.newPage(r, pageType, title)
		p.MountID, p.MountSlot, p.NoIndex = mountID, slot, noindex
		switch pageType {
		case "notification":
			p.Description = "NodeSeek的通知中心，展示私信，@消息，和回复主题"
		}
		p.script(script)
		a.renderPage(w, r, a.renderName(r, pageType, "blank"), p)
	}
}

func (a *App) pageSpace(w http.ResponseWriter, r *http.Request) {
	uid, err := strconv.ParseInt(chi.URLParam(r, "uid"), 10, 64)
	if err != nil {
		expressNotFound(w, r)
		return
	}
	if a.nextUI(r) {
		a.pageSpaceNext(w, r, uid)
		return
	}
	p := a.newPage(r, "space", a.cfg.SiteName+"-用户空间")
	p.MountID, p.MountSlot = "user-space-mount", 1
	if profile, err := a.nsAvailableProfile(r.Context(), uid); err == nil {
		p.Data = profile
		p.script("ns-claim.js")
	}
	p.script("userSpace.b68a7b83544394bd4593.js")
	a.renderPage(w, r, "space", p)
}

// pageMember: /member?t=name redirects to the profile; /member?q= searches.
func (a *App) pageMember(w http.ResponseWriter, r *http.Request) {
	if t := r.URL.Query().Get("t"); t != "" || r.URL.Query().Has("t") {
		m, err := a.memberByName(r.Context(), t)
		if err != nil || m == nil {
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			w.WriteHeader(404)
			w.Write([]byte("Not Found"))
			return
		}
		loc := "/space/" + itoa(m.ID)
		w.Header().Set("Location", loc)
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusFound)
		w.Write([]byte("<p>Found. Redirecting to " + loc + "</p>"))
		return
	}
	p := a.newPage(r, "findUser", a.cfg.SiteName)
	p.MountID, p.MountSlot, p.NoIndex = "findUser-mount", 4, true
	p.script("findUser.d68fdf0338bda5865009.js")
	a.renderPage(w, r, a.renderName(r, "findUser", "blank"), p)
}

// pageLeftMounted: three-column pages with a Vue app inside #nsk-body-left.
func (a *App) pageLeftMounted(pageType, title, mountID, script string, slot int) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		p := a.newPage(r, pageType, title)
		p.threeCol(a, r)
		p.L.EditorModules = true
		p.MountID, p.LeftMountSlot = mountID, slot
		p.script(script)
		a.renderPage(w, r, a.renderName(r, pageType, "blank"), p)
	}
}

// pageAuthLeft: signIn / emailSignIn / invite (Vite loader mounts into
// #nsk-body-left-block).
func (a *App) pageAuthLeft(pageType, title string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		p := a.newPage(r, pageType, title)
		p.threeCol(a, r)
		p.L.EditorModules = true
		a.renderPage(w, r, a.renderName(r, pageType, "blank"), p)
	}
}

// pageFrame: register / setting (mounted into #nsk-frame-block).
func (a *App) pageFrame(pageType, title string, noindex bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		p := a.newPage(r, pageType, title)
		p.NoIndex = noindex
		if pageType == "setting" {
			p.Description = "设置中心"
		}
		a.renderPage(w, r, a.renderName(r, pageType, "blank"), p)
	}
}

type friendView struct{ URL, Name, Icon string }

func (a *App) pageFriends(w http.ResponseWriter, r *http.Request) {
	p := a.newPage(r, "friends", a.cfg.SiteName+"的朋友们")
	p.Description = "如需交换友链，请联系telegram: " + a.cfg.TelegramHandle
	list := []friendView{}
	rows, err := a.db.Query(r.Context(), `SELECT url, name, icon FROM friend_links ORDER BY sort, id`)
	if err == nil {
		for rows.Next() {
			var f friendView
			if rows.Scan(&f.URL, &f.Name, &f.Icon) == nil {
				list = append(list, f)
			}
		}
		rows.Close()
	}
	p.Data = list
	a.renderPage(w, r, "friends", p)
}

type providerView struct {
	MemberID   int64
	Name, Logo string
}

func (a *App) pageProviders(w http.ResponseWriter, r *http.Request) {
	p := a.newPage(r, "providers", a.cfg.SiteName+"-商家合作")
	p.Description = "商家合作 | " + a.cfg.SiteName
	list := []providerView{}
	rows, err := a.db.Query(r.Context(), `SELECT COALESCE(member_id,0), name, logo FROM providers ORDER BY sort, id`)
	if err == nil {
		for rows.Next() {
			var v providerView
			if rows.Scan(&v.MemberID, &v.Name, &v.Logo) == nil {
				list = append(list, v)
			}
		}
		rows.Close()
	}
	p.Data = list
	a.renderPage(w, r, "providers", p)
}

func (a *App) pageLucky(w http.ResponseWriter, r *http.Request) {
	p := a.newPage(r, "lucky", a.cfg.SiteName+"-抽奖程序")
	p.Description = a.cfg.SiteName + "抽奖程序"
	if a.nextUI(r) && a.tplNext["lucky"] != nil {
		a.renderNext(w, r, "lucky", p)
		return
	}
	a.render(w, r, "lucky", "lucky", p, 0)
}

func (a *App) pageStardustPayment(w http.ResponseWriter, r *http.Request) {
	p := a.newPage(r, "", a.cfg.SiteName+"-星辰付款")
	p.cfg = pageConfig{} // no temp-script on this page
	a.render(w, r, "blank", "stardustPayment", p, 0)
}

func (a *App) robots(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	fmt.Fprintf(w, "User-agent: *\nDisallow: /api/\n\nSitemap: %s/sitemap.xml\n", a.cfg.SiteURL)
}

func (a *App) sitemap(w http.ResponseWriter, r *http.Request) {
	type u struct {
		Loc     string `xml:"loc"`
		LastMod string `xml:"lastmod,omitempty"`
	}
	type set struct {
		XMLName xml.Name `xml:"urlset"`
		NS      string   `xml:"xmlns,attr"`
		URLs    []u      `xml:"url"`
	}
	s := set{NS: "http://www.sitemaps.org/schemas/sitemap/0.9"}
	s.URLs = append(s.URLs, u{Loc: a.cfg.SiteURL + "/"})
	for _, c := range a.visibleCategories(nil) {
		s.URLs = append(s.URLs, u{Loc: a.cfg.SiteURL + "/categories/" + c.Key})
	}
	rows, err := a.db.Query(r.Context(), `SELECT p.id, p.last_comment_at FROM posts p WHERE NOT p.deleted AND NOT p.pending AND p.rank=0
		AND p.category NOT IN (SELECT key FROM categories WHERE login_required) ORDER BY p.last_comment_at DESC LIMIT 5000`)
	if err == nil {
		for rows.Next() {
			var id int64
			var t time.Time
			if rows.Scan(&id, &t) == nil {
				s.URLs = append(s.URLs, u{Loc: a.cfg.SiteURL + "/post-" + itoa(id) + "-1", LastMod: t.UTC().Format("2006-01-02")})
			}
		}
		rows.Close()
	}
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.Write([]byte(xml.Header))
	xml.NewEncoder(w).Encode(s)
}

func (a *App) rss(w http.ResponseWriter, r *http.Request) {
	type item struct {
		Title    string `xml:"title"`
		Link     string `xml:"link"`
		GUID     string `xml:"guid"`
		PubDate  string `xml:"pubDate"`
		Category string `xml:"category"`
		Creator  string `xml:"author"`
	}
	type channel struct {
		Title string `xml:"title"`
		Link  string `xml:"link"`
		Desc  string `xml:"description"`
		Items []item `xml:"item"`
	}
	type rssDoc struct {
		XMLName xml.Name `xml:"rss"`
		Version string   `xml:"version,attr"`
		Channel channel  `xml:"channel"`
	}
	doc := rssDoc{Version: "2.0", Channel: channel{Title: a.cfg.SiteName, Link: a.cfg.SiteURL, Desc: defaultDescription}}
	rows, err := a.db.Query(r.Context(), `SELECT p.id, p.title, p.created_at, p.category, m.name FROM posts p JOIN members m ON m.id=p.member_id
		WHERE NOT p.deleted AND NOT p.pending AND p.rank=0 AND p.category NOT IN (SELECT key FROM categories WHERE login_required)
		ORDER BY p.created_at DESC LIMIT 50`)
	if err == nil {
		for rows.Next() {
			var it item
			var id int64
			var t time.Time
			if rows.Scan(&id, &it.Title, &t, &it.Category, &it.Creator) == nil {
				it.Link = a.cfg.SiteURL + "/post-" + itoa(id) + "-1"
				it.GUID = it.Link
				it.PubDate = t.UTC().Format(time.RFC1123Z)
				doc.Channel.Items = append(doc.Channel.Items, it)
			}
		}
		rows.Close()
	}
	w.Header().Set("Content-Type", "application/rss+xml; charset=utf-8")
	w.Write([]byte(xml.Header))
	xml.NewEncoder(w).Encode(doc)
}

func (a *App) appendCSS(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/css; charset=utf-8")
	w.Header().Set("Cache-Control", "public, max-age=86400")
	w.Write([]byte(a.setting(r.Context(), "append_css")))
}

func (a *App) userStyle(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(strings.TrimSuffix(chi.URLParam(r, "file"), ".css"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	var css string
	a.db.QueryRow(r.Context(), `SELECT custom_style FROM members WHERE id=$1`, id).Scan(&css)
	w.Header().Set("Content-Type", "text/css; charset=utf-8")
	w.Header().Set("Cache-Control", "public, max-age=86400")
	// a stylesheet cannot break out of its file, but keep "</style" harmless anyway
	w.Write([]byte(strings.ReplaceAll(css, "</", "<\\/")))
}

var _ = template.HTML("")
