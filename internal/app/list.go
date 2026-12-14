package app

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
)

type postItem struct {
	ID                   int64
	Title                string
	Target               string
	Rank                 int
	Award, Pinned        bool
	Locked, Blocked      bool
	OP                   MemberRef
	Views                int64
	Replies, Comments    int
	LastCommenter        MemberRef
	LastCommentLink      string
	LastCommentFormatted string
	LastCommentISO       string
	LastCommentRel       string
	Category             Category
	IsAnnouncement       bool
	Rotate               bool
	lastFloor            int
	memberID             int64
}

type pagerLink struct {
	N   int
	URL string
	Cur bool
}

type pager struct {
	Class       string
	Prev, Next  string
	First, Last *pagerLink
	Pages       []pagerLink
}

// buildPager mirrors the original: a window of 5 (3 on mobile) pages around
// the current page plus first/last shortcuts.
func buildPager(class string, cur, total int, mobile bool, urlFor func(int) string) *pager {
	if total < 1 {
		total = 1
	}
	win := 5
	if mobile {
		win = 3
	}
	p := &pager{Class: class}
	if cur > 1 {
		p.Prev = urlFor(cur - 1)
	}
	if cur < total {
		p.Next = urlFor(cur + 1)
	}
	start, end := 1, total
	if total > win {
		start = cur - win/2
		if start < 1 {
			start = 1
		}
		end = start + win - 1
		if end > total {
			end = total
			start = end - win + 1
		}
	}
	if start > 1 {
		p.First = &pagerLink{N: 1, URL: urlFor(1)}
	}
	if end < total {
		p.Last = &pagerLink{N: total, URL: urlFor(total)}
	}
	for i := start; i <= end; i++ {
		p.Pages = append(p.Pages, pagerLink{N: i, URL: urlFor(i), Cur: i == cur})
	}
	return p
}

type listData struct {
	SortByPostTime bool
	PagerTop       *pager
	Carousel       bool
	Posts          []postItem
	PagerBottom    *pager
}

type rotateTopic struct {
	OP struct {
		UID     int64  `json:"uid"`
		Name    string `json:"name"`
		Avatar  string `json:"avatar"`
		Profile string `json:"profile"`
	} `json:"op"`
	LastCommenter struct {
		UID     int64  `json:"uid"`
		Name    string `json:"name"`
		Profile string `json:"profile"`
	} `json:"lastCommenter"`
	TitleText               string `json:"titleText"`
	TitleLink               string `json:"titleLink"`
	PostID                  int64  `json:"postId"`
	IsAnnouncement          bool   `json:"isAnnouncement"`
	Views                   string `json:"views"`
	Comments                int    `json:"comments"`
	LastCommentDate         string `json:"lastCommentDate"`
	LastCommentDateFormated string `json:"lastCommentDateFormated"`
	LastCommentDateRel      string `json:"lastCommentDateRel"`
	LastCommentLink         string `json:"lastCommentLink"`
	Category                string `json:"category"`
	CategoryWord            string `json:"categoryWord"`
	CategoryLink            string `json:"categoryLink"`
	Rank                    int    `json:"rank"`
	Pined                   bool   `json:"pined"`
	Locked                  bool   `json:"locked"`
	Award                   bool   `json:"award"`
	Blocked                 bool   `json:"blocked"`
}

func toRotate(p postItem) rotateTopic {
	var t rotateTopic
	t.OP.UID, t.OP.Name = p.OP.ID, p.OP.Name
	t.OP.Avatar = "/avatar/" + itoa(p.OP.ID) + ".png"
	t.OP.Profile = "/space/" + itoa(p.OP.ID)
	t.LastCommenter.UID, t.LastCommenter.Name = p.LastCommenter.ID, p.LastCommenter.Name
	t.LastCommenter.Profile = "/space/" + itoa(p.LastCommenter.ID)
	t.TitleText, t.TitleLink, t.PostID = p.Title, "/post-"+itoa(p.ID)+"-1", p.ID
	t.IsAnnouncement = p.IsAnnouncement
	t.Views = itoa(p.Views)
	t.Comments = p.Comments
	t.LastCommentDate, t.LastCommentDateFormated, t.LastCommentDateRel = p.LastCommentISO, p.LastCommentFormatted, p.LastCommentRel
	t.LastCommentLink = p.LastCommentLink
	t.Category, t.CategoryWord, t.CategoryLink = p.Category.Key, p.Category.CnText, "/categories/"+p.Category.Key
	t.Rank, t.Pined, t.Locked, t.Award, t.Blocked = p.Rank, true, p.Locked, p.Award, p.Blocked
	return t
}

// visibilitySQL restricts posts to those the viewer may read. Arguments are
// appended to args; the fragment references alias p.
// Posts waiting for review are listed for their author only.
func visibilitySQL(me *Member, args *[]any) string {
	if me == nil {
		return ` AND NOT p.pending AND p.rank = 0 AND p.category NOT IN (SELECT key FROM categories WHERE login_required)`
	}
	if me.Admin() {
		*args = append(*args, me.ID)
		return fmt.Sprintf(` AND (NOT p.pending OR p.member_id = $%d)`, len(*args))
	}
	*args = append(*args, me.Rank(), me.ID)
	n := len(*args)
	return fmt.Sprintf(` AND (NOT p.pending OR p.member_id = $%d) AND (p.rank <= $%d OR p.member_id = $%d)`, n, n-1, n)
}

func canRead(me *Member, rank int, authorID int64, cat *Category) bool {
	if cat != nil && cat.LoginRequired && me == nil {
		return false
	}
	if rank == 0 {
		return true
	}
	if me == nil {
		return false
	}
	if me.Admin() || me.ID == authorID {
		return true
	}
	return rank != 255 && me.Rank() >= rank
}

const postItemCols = `p.id, p.title, p.rank, p.award, p.pinned, p.locked, p.views, p.comment_count, p.last_floor,
	p.last_comment_at, p.category, p.member_id, m.name, p.last_commenter_id, lc.name, p.is_announcement, p.rotate`

const postItemFrom = ` FROM posts p JOIN members m ON m.id=p.member_id JOIN members lc ON lc.id=p.last_commenter_id `

func (a *App) scanPostItems(ctx context.Context, me *Member, q string, args ...any) ([]postItem, error) {
	rows, err := a.db.Query(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	blocked := a.blockedSet(ctx, me)
	pending := map[int64]*postItem{}
	var out []postItem
	for rows.Next() {
		var p postItem
		var lastAt time.Time
		var cat string
		if err := rows.Scan(&p.ID, &p.Title, &p.Rank, &p.Award, &p.Pinned, &p.Locked, &p.Views, &p.Comments,
			&p.lastFloor, &lastAt, &cat, &p.OP.ID, &p.OP.Name, &p.LastCommenter.ID, &p.LastCommenter.Name,
			&p.IsAnnouncement, &p.Rotate); err != nil {
			return nil, err
		}
		p.memberID = p.OP.ID
		p.Replies = p.Comments - 1
		if c := a.category(cat); c != nil {
			p.Category = *c
		} else {
			p.Category = Category{Key: cat, CnText: cat}
		}
		p.LastCommentLink = fmt.Sprintf("/post-%d-%d#%d", p.ID, pageOfFloor(p.lastFloor), p.lastFloor)
		p.LastCommentISO, p.LastCommentFormatted, p.LastCommentRel = isoTime(lastAt), fmtTime(lastAt), relTime(lastAt)
		p.Blocked = blocked[p.OP.ID]
		out = append(out, p)
	}
	for i := range out {
		pending[out[i].ID] = &out[i]
	}
	a.addPendingViews(ctx, pending)
	return out, rows.Err()
}

func (a *App) addPendingViews(ctx context.Context, items map[int64]*postItem) {
	if len(items) == 0 {
		return
	}
	fields := make([]string, 0, len(items))
	for id := range items {
		fields = append(fields, itoa(id))
	}
	vals, err := a.rdb.HMGet(ctx, "views:pending", fields...).Result()
	if err != nil {
		return
	}
	for i, v := range vals {
		if s, ok := v.(string); ok {
			n, _ := strconv.ParseInt(s, 10, 64)
			id, _ := strconv.ParseInt(fields[i], 10, 64)
			items[id].Views += n
		}
	}
}

type listQuery struct {
	where    string // extra SQL conditions (alias p)
	args     []any
	page     int
	postTime bool
	pinned   bool // pinned posts first on page 1
	order    string // overrides the ORDER BY clause
}

// listPosts returns the visible posts of a page and the number of pages.
func (a *App) listPosts(ctx context.Context, me *Member, q listQuery) ([]postItem, int, error) {
	args := append([]any{}, q.args...)
	where := ` WHERE NOT p.deleted` + q.where + visibilitySQL(me, &args)
	order := ` ORDER BY p.last_comment_at DESC, p.id DESC`
	if q.postTime {
		order = ` ORDER BY p.created_at DESC, p.id DESC`
	}
	if q.order != "" {
		order = q.order
	}
	var total int
	if err := a.db.QueryRow(ctx, `SELECT count(*) FROM posts p`+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	pages := (total + postsPerPage - 1) / postsPerPage
	if pages > maxListPages {
		pages = maxListPages
	}
	if pages < 1 {
		pages = 1
	}
	var out []postItem
	if q.pinned && q.page == 1 {
		pinned, err := a.scanPostItems(ctx, me, `SELECT `+postItemCols+postItemFrom+where+` AND p.pinned`+order, args...)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, pinned...)
	}
	pw := where
	if q.pinned {
		pw += ` AND NOT p.pinned`
	}
	args = append(args, postsPerPage, (q.page-1)*postsPerPage)
	items, err := a.scanPostItems(ctx, me, fmt.Sprintf(`SELECT `+postItemCols+postItemFrom+pw+order+` LIMIT $%d OFFSET $%d`, len(args)-1, len(args)), args...)
	if err != nil {
		return nil, 0, err
	}
	return append(out, items...), pages, nil
}

func pageParam(r *http.Request) (int, bool) {
	s := chi.URLParam(r, "n")
	if s == "" {
		return 1, true
	}
	n, err := strconv.Atoi(s)
	if err != nil || n < 1 || n > maxListPages {
		return 0, false
	}
	return n, true
}

// sortPref reads ?sortBy= and remembers it in a cookie.
func sortPref(w http.ResponseWriter, r *http.Request) bool {
	s := r.URL.Query().Get("sortBy")
	if s == "postTime" || s == "replyTime" {
		http.SetCookie(w, &http.Cookie{Name: "sortBy", Value: s, Path: "/", MaxAge: 365 * 86400, SameSite: http.SameSiteLaxMode})
		return s == "postTime"
	}
	if c, err := r.Cookie("sortBy"); err == nil {
		return c.Value == "postTime"
	}
	return false
}

func (a *App) homeWhere(ctx context.Context, me *Member) (string, []any) {
	// categories hidden from the index, with per-user overrides for customizable ones
	hidden := []string{}
	overrides := map[string]bool{}
	if me != nil {
		rows, err := a.db.Query(ctx, `SELECT category, show_in_index FROM homepage_prefs WHERE member_id=$1`, me.ID)
		if err == nil {
			for rows.Next() {
				var k string
				var v bool
				if rows.Scan(&k, &v) == nil {
					overrides[k] = v
				}
			}
			rows.Close()
		}
	}
	for _, c := range a.categories() {
		show := c.ShowInIndex
		if v, ok := overrides[c.Key]; ok && c.Customizable {
			show = v
		}
		if !show {
			hidden = append(hidden, c.Key)
		}
	}
	return ` AND NOT (p.category = ANY($1))`, []any{hidden}
}

func (a *App) listPage(w http.ResponseWriter, r *http.Request, pageType, title string, q listQuery, urlFor func(int) string, configure func(*Page)) {
	me := currentUser(r)
	posts, pages, err := a.listPosts(r.Context(), me, q)
	if err != nil {
		a.serverError(w, err)
		return
	}
	if q.page > pages {
		expressNotFound(w, r)
		return
	}
	p := a.newPage(r, pageType, title)
	p.threeCol(a, r)
	p.L.EditorModules = true
	ld := &listData{SortByPostTime: q.postTime, Posts: posts}
	ld.PagerTop = buildPager("pager-top", q.page, pages, p.Mobile, urlFor)
	ld.PagerBottom = buildPager("pager-bottom", q.page, pages, p.Mobile, urlFor)
	for i := range ld.Posts {
		ld.Posts[i].Target = ""
	}
	p.Data = ld
	if configure != nil {
		configure(p)
	}
	a.renderPage(w, r, "list", p)
}

func (a *App) rotateTopics(ctx context.Context, me *Member) []rotateTopic {
	args := []any{}
	items, err := a.scanPostItems(ctx, me, `SELECT `+postItemCols+postItemFrom+` WHERE NOT p.deleted AND p.rotate`+
		visibilitySQL(me, &args)+` ORDER BY p.id DESC LIMIT 20`, args...)
	out := []rotateTopic{}
	if err != nil {
		return out
	}
	for _, it := range items {
		out = append(out, toRotate(it))
	}
	return out
}

func (a *App) pageHome(w http.ResponseWriter, r *http.Request) {
	page, valid := pageParam(r)
	if !valid {
		expressNotFound(w, r)
		return
	}
	me := currentUser(r)
	where, args := a.homeWhere(r.Context(), me)
	q := listQuery{where: where, args: args, page: page, postTime: sortPref(w, r), pinned: true}
	a.listPage(w, r, "list", a.cfg.SiteName, q, func(n int) string { return "/page-" + itoa(n) }, func(p *Page) {
		p.L.Stardust = true
		p.Data.(*listData).Carousel = true
		rt := a.rotateTopics(r.Context(), me)
		p.cfg.RotateTopics = &rt
		if page == 1 && r.URL.Path == "/" {
			p.ShowFriendCol = true
			p.FooterFriends = a.footerFriends(r.Context())
		}
	})
}

func (a *App) pageCategory(w http.ResponseWriter, r *http.Request) {
	page, valid := pageParam(r)
	cat := a.category(chi.URLParam(r, "cat"))
	me := currentUser(r)
	if !valid || cat == nil {
		w.WriteHeader(404)
		return
	}
	if cat.LoginRequired && me == nil {
		writeJSONStatus(w, 400, fail("Wrong category"))
		return
	}
	q := listQuery{where: ` AND p.category = $1`, args: []any{cat.Key}, page: page, postTime: sortPref(w, r), pinned: true}
	a.listPage(w, r, "list", cat.CnText+"版块", q, func(n int) string { return "/categories/" + cat.Key + "/page-" + itoa(n) }, func(p *Page) {
		p.Description = cat.Description
		p.CurrentCategory = cat.Key
		p.L.Stardust = true
		p.Data.(*listData).Carousel = true
		rt := a.rotateTopics(r.Context(), me)
		p.cfg.RotateTopics = &rt
	})
}

func (a *App) pageAward(w http.ResponseWriter, r *http.Request) {
	page, valid := pageParam(r)
	if !valid {
		expressNotFound(w, r)
		return
	}
	q := listQuery{where: ` AND p.award`, page: page, postTime: sortPref(w, r)}
	a.listPage(w, r, "award", a.cfg.SiteName+"-精品贴", q, func(n int) string { return "/award/page-" + itoa(n) }, nil)
}

func (a *App) pageSearch(w http.ResponseWriter, r *http.Request) {
	qs := r.URL.Query()
	kw := strings.TrimSpace(qs.Get("q"))
	page, _ := strconv.Atoi(qs.Get("page"))
	if page < 1 {
		page = 1
	}
	if page > maxListPages {
		page = maxListPages
	}
	catKey := qs.Get("category")
	sortBy := qs.Get("sortBy")
	q := listQuery{page: page, postTime: sortBy == "postTime"}
	args := []any{}
	where := ""
	// Full-text search over titles and post bodies (see search.go). The
	// default order is relevance; sortBy=postTime/replyTime orders by date.
	if tsq := searchQuery(kw); tsq != "" {
		args = append(args, tsq)
		where += ` AND p.search_vec @@ $1::tsquery`
		if sortBy != "postTime" && sortBy != "replyTime" {
			q.order = ` ORDER BY ts_rank_cd(p.search_vec, $1::tsquery) DESC, p.last_comment_at DESC, p.id DESC`
		}
	} else {
		where += ` AND false`
	}
	if c := a.category(catKey); c != nil {
		args = append(args, c.Key)
		where += fmt.Sprintf(` AND p.category = $%d`, len(args))
	}
	q.where, q.args = where, args
	urlFor := func(n int) string {
		v := url.Values{}
		v.Set("q", kw)
		if catKey != "" {
			v.Set("category", catKey)
		}
		if n > 1 {
			v.Set("page", itoa(n))
		}
		if s := qs.Get("sortBy"); s != "" {
			v.Set("sortBy", s)
		}
		return "/search?" + encodeOrdered(v, []string{"q", "category", "page", "sortBy"})
	}
	a.listPage(w, r, "search", a.cfg.SiteName+"-搜索", q, urlFor, func(p *Page) {
		p.NoIndex = true
		for i := range p.Data.(*listData).Posts {
			p.Data.(*listData).Posts[i].Target = "_blank"
		}
	})
}

func encodeOrdered(v url.Values, order []string) string {
	var parts []string
	for _, k := range order {
		if val, ok := v[k]; ok && len(val) > 0 {
			parts = append(parts, url.QueryEscape(k)+"="+url.QueryEscape(val[0]))
		}
	}
	return strings.Join(parts, "&")
}

func likeEscape(s string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s)
}

func (a *App) footerFriends(ctx context.Context) []FriendLink {
	out := []FriendLink{}
	rows, err := a.db.Query(ctx, `SELECT name, url, icon FROM friend_links WHERE in_footer ORDER BY sort, id`)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var f FriendLink
		if rows.Scan(&f.Name, &f.URL, &f.Icon) == nil {
			out = append(out, f)
		}
	}
	return out
}
