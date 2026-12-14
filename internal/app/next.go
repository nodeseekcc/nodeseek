package app

// The rewritten frontend ("next"). Pages are rendered here from the same
// handlers and page data as the classic UI. Until it replaces the classic UI
// it is opt-in: ?ui=next sets a cookie, ?ui=classic clears it.

import (
	"bytes"
	"encoding/json"
	"fmt"
	"html/template"
	"io/fs"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const nextEntry = "src/main.ts"

type nextAssets struct {
	JS  string
	CSS []string
}

// loadNextAssets reads the Vite manifest of web/frontend's build.
func loadNextAssets(publicDir string) (*nextAssets, error) {
	b, err := os.ReadFile(filepath.Join(publicDir, "static", "next", ".vite", "manifest.json"))
	if err != nil {
		return nil, err
	}
	var m map[string]struct {
		File string   `json:"file"`
		CSS  []string `json:"css"`
	}
	if err := json.Unmarshal(b, &m); err != nil {
		return nil, err
	}
	e, ok := m[nextEntry]
	if !ok {
		return nil, fmt.Errorf("manifest has no %s", nextEntry)
	}
	out := &nextAssets{JS: "/static/next/" + e.File}
	for _, c := range e.CSS {
		out.CSS = append(out.CSS, "/static/next/"+c)
	}
	return out, nil
}

var nextFuncs = template.FuncMap{
	"rel":  relISO,
	"num":  fmtCount,
	"dict": dict,
	"add":  func(a, b int) int { return a + b },
	"seq": func(from, to int) []int {
		var out []int
		for i := from; i <= to; i++ {
			out = append(out, i)
		}
		return out
	},
	"iso":   isoTime,
	"date":  func(t time.Time) string { return t.In(cst).Format("2006-01-02") },
	"stamp": func(t time.Time) string { return t.In(cst).Format("2006-01-02 15:04") },
}

func dict(kv ...any) map[string]any {
	m := make(map[string]any, len(kv)/2)
	for i := 0; i+1 < len(kv); i += 2 {
		m[kv[i].(string)] = kv[i+1]
	}
	return m
}

func loadNextTemplates(fsys fs.FS) (map[string]*template.Template, error) {
	base := template.New("next").Funcs(nextFuncs)
	for _, n := range []string{"next/layout.tmpl", "next/partials.tmpl", "next/icons.tmpl"} {
		b, err := fs.ReadFile(fsys, n)
		if err != nil {
			return nil, err
		}
		if _, err := base.New(n).Parse(string(b)); err != nil {
			return nil, err
		}
	}
	pages, err := fs.Glob(fsys, "next/pages/*.tmpl")
	if err != nil {
		return nil, err
	}
	out := map[string]*template.Template{}
	for _, p := range pages {
		b, err := fs.ReadFile(fsys, p)
		if err != nil {
			return nil, err
		}
		t, err := base.Clone()
		if err != nil {
			return nil, err
		}
		if _, err := t.New(p).Parse(string(b)); err != nil {
			return nil, err
		}
		out[strings.TrimSuffix(filepath.Base(p), ".tmpl")] = t
	}
	return out, nil
}

// initNext enables the next UI when both its templates and its build exist.
func (a *App) initNext() {
	assets, err := loadNextAssets(a.cfg.PublicDir)
	if err != nil {
		log.Printf("next UI disabled: %v (run `make frontend-next`)", err)
		return
	}
	tpl, err := loadNextTemplates(a.templateFS())
	if err != nil {
		log.Printf("next UI disabled: %v", err)
		return
	}
	a.nextAssets, a.tplNext = assets, tpl
}

func (a *App) nextUI(r *http.Request) bool {
	if a.tplNext == nil {
		return false
	}
	if v := r.URL.Query().Get("ui"); v != "" {
		return v == "next"
	}
	c, err := r.Cookie("ui")
	return err == nil && c.Value == "next"
}

// uiToggle remembers ?ui=next / ?ui=classic.
func (a *App) uiToggle(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Query().Get("ui") {
		case "next":
			http.SetCookie(w, &http.Cookie{Name: "ui", Value: "next", Path: "/", MaxAge: 365 * 86400, SameSite: http.SameSiteLaxMode, Secure: a.cfg.CookieSecure})
		case "classic":
			http.SetCookie(w, &http.Cookie{Name: "ui", Value: "", Path: "/", MaxAge: -1})
		}
		next.ServeHTTP(w, r)
	})
}

// ---- view model -----------------------------------------------------------

type seoInfo struct {
	Title, Description string
	Canonical          string
	Prev, NextURL      string
	Robots             string
	OGType, OGImage    string
	Published, Section string
	JSONLD             []template.JS
}

type nextView struct {
	Assets   *nextAssets
	SEO      seoInfo
	Theme    string // "", "light" or "dark"
	Unread   int
	Query    string
	Heading  string
	Sub      string
	SiteDesc string

	PostData    *postData
	PostCreated string
	Reactions   map[int64]*pdComment
	Featured    []rotateTopic
	Profile     *profileView

	// phase 2: interactive pages
	Thread         template.JS // JSON for thread.ts, see threadJSON
	Turnstile      string      // site key; empty disables the widget
	Cats           []Category  // categories the viewer may post in
	MaxRank        int
	InviteRequired bool

	// phase 3
	Notify   *notifyView
	Settings *settingsView
}

type profileView struct {
	Member   *Member
	Level    int
	Followed bool
	Readme   template.HTML
	Posts    []postItem
	Pager    *pager
	Self     bool
}

func (a *App) renderNext(w http.ResponseWriter, r *http.Request, name string, p *Page) {
	t := a.tplNext[name]
	nv := &nextView{Assets: a.nextAssets, SiteDesc: a.siteDescription(), Turnstile: a.cfg.TurnstileSiteKey}
	if c, err := r.Cookie("colorscheme"); err == nil && (c.Value == "dark" || c.Value == "light") {
		nv.Theme = c.Value
	}
	if cu, ok := p.cfg.User.(configUser); ok {
		nv.Unread = cu.UnViewedCount.All
	}
	if p.cfg.RotateTopics != nil {
		nv.Featured = *p.cfg.RotateTopics
		if len(nv.Featured) > 6 {
			nv.Featured = nv.Featured[:6]
		}
	}
	if pv, ok := p.Data.(*profileView); ok {
		nv.Profile = pv
	}
	p.Next = nv
	if !a.loadNextData(w, r, name, nv) {
		return
	}
	a.buildSEO(r, name, p)

	var buf bytes.Buffer
	if err := t.ExecuteTemplate(&buf, "layout", p); err != nil {
		log.Printf("render next %s: %v", name, err)
		http.Error(w, "Internal Server Error", 500)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Vary", "Cookie")
	w.Write(buf.Bytes())
}

// ---- SEO --------------------------------------------------------------------

func (a *App) siteDescription() string {
	if a.cfg.SiteDescription != "" {
		return a.cfg.SiteDescription
	}
	return a.cfg.SiteName + "：讨论 VPS、服务器、网络与开发的中文社区"
}

func ldJSON(v any) template.JS {
	b, err := json.Marshal(v) // escapes <, > and &, so it is safe inside <script>
	if err != nil {
		return ""
	}
	return template.JS(b)
}

func person(base string, id int64, name string) map[string]any {
	return map[string]any{"@type": "Person", "name": name, "url": base + "/space/" + itoa(id)}
}

func breadcrumbs(items ...[2]string) template.JS {
	list := []any{}
	for i, it := range items {
		e := map[string]any{"@type": "ListItem", "position": i + 1, "name": it[0]}
		if it[1] != "" {
			e["item"] = it[1]
		}
		list = append(list, e)
	}
	return ldJSON(map[string]any{"@context": "https://schema.org", "@type": "BreadcrumbList", "itemListElement": list})
}

func pagerCur(pg *pager) int {
	if pg == nil {
		return 1
	}
	for _, l := range pg.Pages {
		if l.Cur {
			return l.N
		}
	}
	return 1
}

func (a *App) buildSEO(r *http.Request, name string, p *Page) {
	base := a.cfg.SiteURL
	site := a.cfg.SiteName
	nv := p.Next
	s := &nv.SEO
	s.Canonical = base + r.URL.Path
	s.OGType = "website"
	s.OGImage = base + "/static/image/brand/icon-512.png"
	s.Description = a.siteDescription()
	if p.NoIndex {
		s.Robots = "noindex, follow"
	}
	abs := func(u string) string {
		if u == "" {
			return ""
		}
		return base + u
	}
	paged := func(title string, n int) string {
		if n > 1 {
			return title + " - 第 " + itoa(n) + " 页"
		}
		return title
	}

	switch name {
	case "list":
		ld, _ := p.Data.(*listData)
		n := 1
		if ld != nil {
			n = pagerCur(ld.PagerTop)
			s.Prev, s.NextURL = abs(ld.PagerTop.Prev), abs(ld.PagerTop.Next)
		}
		switch {
		case p.PageType == "search":
			nv.Query = r.URL.Query().Get("q")
			nv.Heading = "搜索"
			if nv.Query != "" {
				nv.Heading = "搜索：" + nv.Query
			}
			s.Title = nv.Heading + " - " + site
			s.Robots = "noindex, follow"
			s.Prev, s.NextURL = "", ""
		case p.PageType == "award":
			nv.Heading, nv.Sub = "精华主题", "由管理员推荐的优质内容"
			s.Title = paged("精华主题", n) + " - " + site
			s.JSONLD = append(s.JSONLD, breadcrumbs([2]string{site, base + "/"}, [2]string{"精华主题", ""}))
		case p.CurrentCategory != "":
			cat := a.category(p.CurrentCategory)
			nv.Heading = cat.CnText
			nv.Sub = cat.Description
			if cat.Description != "" {
				s.Description = cat.Description
			} else {
				s.Description = site + " " + cat.CnText + "版块的最新主题"
			}
			s.Title = paged(cat.CnText, n) + " - " + site
			s.JSONLD = append(s.JSONLD, breadcrumbs([2]string{site, base + "/"}, [2]string{cat.CnText, ""}))
		default:
			nv.Heading = "最新主题"
			s.Title = site
			if n > 1 {
				s.Title = paged("最新主题", n) + " - " + site
			} else {
				s.JSONLD = append(s.JSONLD, ldJSON(map[string]any{
					"@context": "https://schema.org", "@type": "WebSite", "name": site, "url": base + "/",
					"potentialAction": map[string]any{
						"@type": "SearchAction", "target": base + "/search?q={search_term_string}",
						"query-input": "required name=search_term_string",
					},
				}))
			}
		}
		if n > 1 && p.PageType != "search" {
			s.Description = paged(s.Description, n)
		}

	case "post":
		d, _ := p.Data.(*postPageData)
		pd := p.cfg.PostData
		if d == nil || pd == nil {
			break
		}
		nv.PostData = pd
		nv.Reactions = map[int64]*pdComment{}
		for i := range pd.Comments {
			nv.Reactions[pd.Comments[i].CommentID] = &pd.Comments[i]
		}
		nv.PostCreated = isoTime(d.Post.CreatedAt)
		nv.Thread = threadJSON(currentUser(r), d.Post, pd)
		n := pd.PostPage
		if d.PagerTop != nil {
			s.Prev, s.NextURL = abs(d.PagerTop.Prev), abs(d.PagerTop.Next)
		}
		s.Title = paged(pd.Title, n) + " - " + site
		s.Description = p.Description
		s.OGType, s.Published, s.Section = "article", nv.PostCreated, pd.CategoryWord
		if d.Post.Rank > 0 || d.Post.Pending {
			s.Robots = "noindex, follow"
		}
		page1 := base + "/post-" + itoa(pd.PostID) + "-1"
		s.JSONLD = append(s.JSONLD, breadcrumbs([2]string{site, base + "/"}, [2]string{pd.CategoryWord, base + pd.CategoryLink}, [2]string{pd.Title, ""}))
		if d.Main != nil {
			views, _ := strconv.ParseInt(pd.Views, 10, 64)
			post := map[string]any{
				"@context": "https://schema.org", "@type": "DiscussionForumPosting",
				"headline": pd.Title, "url": page1, "datePublished": d.Main.CreatedISO,
				"author": person(base, pd.OP.UID, pd.OP.Name),
				"text":   truncRunes(plainTextSpaced(string(d.Main.HTML)), 4000),
				"interactionStatistic": []any{
					map[string]any{"@type": "InteractionCounter", "interactionType": "https://schema.org/ViewAction", "userInteractionCount": views},
					map[string]any{"@type": "InteractionCounter", "interactionType": "https://schema.org/CommentAction", "userInteractionCount": d.Post.CommentCount - 1},
				},
			}
			if pd.CategoryWord != "" {
				post["articleSection"] = pd.CategoryWord
			}
			if rc, ok := nv.Reactions[d.Main.ID]; ok {
				post["interactionStatistic"] = append(post["interactionStatistic"].([]any),
					map[string]any{"@type": "InteractionCounter", "interactionType": "https://schema.org/LikeAction", "userInteractionCount": rc.LikeCount})
			}
			comments := []any{}
			for _, c := range d.Comments {
				if c.Blocked {
					continue
				}
				comments = append(comments, map[string]any{
					"@type": "Comment", "url": page1 + "#" + itoa(c.Floor), "datePublished": c.CreatedISO,
					"author": person(base, c.Poster.ID, c.Poster.Name), "text": truncRunes(plainTextSpaced(string(c.HTML)), 1000),
				})
			}
			if len(comments) > 0 {
				post["comment"] = comments
			}
			s.JSONLD = append(s.JSONLD, ldJSON(post))
		}

	case "signIn", "emailSignIn":
		s.Title = "登录 - " + site
		s.Robots = "noindex, follow"
	case "register":
		s.Title = "注册 - " + site
		s.Description = "注册 " + site + " 账号，参与讨论"
		nv.InviteRequired = a.inviteRequired(r.Context())
	case "board":
		s.Title = "每日签到 - " + site
		s.Description = site + "每日签到与今日签到排行"
	case "progress":
		s.Title = "今日进度 - " + site
		s.Robots = "noindex, nofollow"
	case "credit":
		s.Title = "鸡腿账簿 - " + site
		s.Robots = "noindex, nofollow"
	case "stardust-list":
		s.Title = "星辰账簿 - " + site
		s.Robots = "noindex, nofollow"
	case "fans":
		s.Title = "关注与粉丝 - " + site
		s.Robots = "noindex, nofollow"
	case "invite":
		s.Title = "邀请好友 - " + site
		s.Robots = "noindex, nofollow"
	case "ruling":
		s.Title = "管理记录 - " + site
		s.Robots = "noindex, nofollow"
	case "lucky":
		s.Title = "抽奖 - " + site
		s.Description = site + "抽奖工具：按公开的随机信标从回复楼层中抽取中奖者，结果可复现"
		if r.URL.Query().Has("post") {
			s.Robots = "noindex, follow"
		}
	case "friends":
		s.Title = "友情链接 - " + site
		s.Description = p.Description
	case "providers":
		s.Title = "合作商家 - " + site
		s.Description = p.Description
	case "findUser":
		s.Title = "查找用户 - " + site
		s.Robots = "noindex, follow"
	case "notification":
		s.Title = "通知 - " + site
		s.Robots = "noindex, nofollow"
	case "setting":
		s.Title = "设置 - " + site
		s.Robots = "noindex, nofollow"
	case "new_discussion":
		s.Title = "发布主题 - " + site
		s.Robots = "noindex, nofollow"
		nv.Cats = p.LeftCategories
		if me := currentUser(r); me != nil {
			nv.MaxRank = me.Rank()
		}

	case "space":
		pv := nv.Profile
		if pv == nil {
			break
		}
		m := pv.Member
		n := pagerCur(pv.Pager)
		s.Title = paged(m.Name+" 的主页", n) + " - " + site
		if bio := strings.TrimSpace(derefStr(m.Bio)); bio != "" {
			s.Description = truncRunes(bio, 158)
		} else {
			s.Description = fmt.Sprintf("%s 在 %s 发表了 %d 个主题和 %d 条回复", m.Name, site, m.NPost, m.NComment)
		}
		s.OGType = "profile"
		if pv.Pager != nil {
			s.Prev, s.NextURL = abs(pv.Pager.Prev), abs(pv.Pager.Next)
		}
		if m.HideAll {
			s.Robots = "noindex, follow"
		}
		s.JSONLD = append(s.JSONLD, ldJSON(map[string]any{
			"@context": "https://schema.org", "@type": "ProfilePage", "dateCreated": isoTime(m.CreatedAt),
			"mainEntity": map[string]any{
				"@type": "Person", "name": m.Name, "identifier": itoa(m.ID), "url": base + "/space/" + itoa(m.ID),
				"image": base + "/avatar/" + itoa(m.ID) + ".png", "description": derefStr(m.Bio),
				"interactionStatistic": []any{
					map[string]any{"@type": "InteractionCounter", "interactionType": "https://schema.org/FollowAction", "userInteractionCount": m.NFans},
					map[string]any{"@type": "InteractionCounter", "interactionType": "https://schema.org/WriteAction", "userInteractionCount": m.NPost},
				},
			},
		}))
	}
	if s.Title == "" {
		s.Title = p.Title
	}
}

// ---- profile page -----------------------------------------------------------

func (a *App) pageSpaceNext(w http.ResponseWriter, r *http.Request, uid int64) {
	ctx := r.Context()
	m, err := a.loadMember(ctx, uid)
	if err != nil {
		a.serverError(w, err)
		return
	}
	if m == nil {
		expressNotFound(w, r)
		return
	}
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	if page < 1 {
		page = 1
	}
	me := currentUser(r)
	pv := &profileView{Member: m, Level: m.Rank(), Followed: a.isFollowing(ctx, me, uid), Self: me != nil && me.ID == uid}
	if !m.HideAll {
		posts, pages, err := a.listPosts(ctx, me, listQuery{where: ` AND p.member_id = $1`, args: []any{uid}, page: page, postTime: true})
		if err != nil {
			a.serverError(w, err)
			return
		}
		if page > pages {
			expressNotFound(w, r)
			return
		}
		pv.Posts = posts
		pv.Pager = buildPager("", page, pages, isMobile(r), func(n int) string {
			if n == 1 {
				return "/space/" + itoa(uid)
			}
			return "/space/" + itoa(uid) + "?page=" + itoa(n)
		})
		if rd := strings.TrimSpace(derefStr(m.Readme)); rd != "" {
			if h, err := a.md.Render(rd); err == nil {
				pv.Readme = template.HTML(h)
			}
		}
	}
	p := a.newPage(r, "space", m.Name)
	p.threeCol(a, r)
	p.Data = pv
	a.renderNext(w, r, "space", p)
}

// ---- formatting -------------------------------------------------------------

// plainTextSpaced is plainText that keeps a space where tags or line breaks
// separated words.
func plainTextSpaced(html string) string {
	s := tagRe.ReplaceAllString(html, " ")
	s = strings.NewReplacer("&lt;", "<", "&gt;", ">", "&amp;", "&", "&quot;", `"`, "&#39;", "'").Replace(s)
	return strings.Join(strings.Fields(s), " ")
}

func relTimeZh(t time.Time) string {
	d := time.Since(t)
	switch {
	case d < time.Minute:
		return "刚刚"
	case d < time.Hour:
		return itoa(int(d.Minutes())) + " 分钟前"
	case d < 24*time.Hour:
		return itoa(int(d.Hours())) + " 小时前"
	case d < 30*24*time.Hour:
		return itoa(int(d.Hours()/24)) + " 天前"
	default:
		return t.In(cst).Format("2006-01-02")
	}
}

func relISO(iso string) string {
	t, err := time.Parse(time.RFC3339Nano, iso)
	if err != nil {
		return iso
	}
	return relTimeZh(t)
}

func fmtCount(v any) string {
	var n int64
	switch x := v.(type) {
	case int:
		n = int64(x)
	case int64:
		n = x
	case string:
		n, _ = strconv.ParseInt(x, 10, 64)
	}
	if n < 10000 {
		return strconv.FormatInt(n, 10)
	}
	return strings.TrimSuffix(strconv.FormatFloat(float64(n)/10000, 'f', 1, 64), ".0") + "万"
}
