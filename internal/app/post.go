package app

import (
	"context"
	"errors"
	"html/template"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
)

type Post struct {
	NSPostID        int64
	ID              int64
	MemberID        int64
	Category        string
	Title           string
	Rank            int
	Views           int64
	CommentCount    int
	NextFloor       int
	LastFloor       int
	Pinned, Locked  bool
	Award, Deleted  bool
	Rotate          bool
	Pending         bool
	CollectionCount int
	CreatedAt       time.Time
}

// hiddenFrom reports whether a pending post must be hidden from the viewer
// (pending content is visible to its author and to admins only).
func (p *Post) hiddenFrom(me *Member) bool {
	return p.Pending && (me == nil || (me.ID != p.MemberID && !me.Admin()))
}

const postCols = `id, member_id, category, title, rank, views, comment_count, next_floor, last_floor, pinned, locked,
	award, deleted, rotate, pending, collection_count, created_at, coalesce(ns_post_id,0)`

func (a *App) loadPost(ctx context.Context, q pgx.Tx, id int64, forUpdate bool) (*Post, error) {
	sql := `SELECT ` + postCols + ` FROM posts WHERE id=$1`
	if forUpdate {
		sql += ` FOR UPDATE`
	}
	var row pgx.Row
	if q != nil {
		row = q.QueryRow(ctx, sql, id)
	} else {
		row = a.db.QueryRow(ctx, sql, id)
	}
	p := &Post{}
	err := row.Scan(&p.ID, &p.MemberID, &p.Category, &p.Title, &p.Rank, &p.Views, &p.CommentCount, &p.NextFloor,
		&p.LastFloor, &p.Pinned, &p.Locked, &p.Award, &p.Deleted, &p.Rotate, &p.Pending, &p.CollectionCount, &p.CreatedAt, &p.NSPostID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return p, err
}

// ---- view models ---------------------------------------------------------

type posterView struct {
	ID    int64
	Name  string
	Roles []Role
}

type contentView struct {
	ID               int64
	Floor            int
	Blocked          bool
	Poster           posterView
	IsOP             bool
	CreatedFormatted string
	CreatedISO       string
	CreatedRel       string
	Edited           bool
	EditedFormatted  string
	EditedBy         string
	EditedRel        string
	Category         *Category
	Pinned, Hot      bool
	HTML             template.HTML
	Signature        template.HTML
}

type pdPosterRole struct {
	Name        string `json:"name"`
	DisplayText string `json:"display_text"`
}

type pdComment struct {
	CommentID  int64 `json:"commentId"`
	Hot        bool  `json:"hot"`
	Pined      bool  `json:"pined"`
	FloorIndex int   `json:"floorIndex"`
	Poster     struct {
		Name    string         `json:"name"`
		UID     int64          `json:"uid"`
		Info    string         `json:"info"`
		Avatar  string         `json:"avatar"`
		Profile string         `json:"profile"`
		IsOp    bool           `json:"isOp"`
		IsMe    bool           `json:"isMe"`
		Roles   []pdPosterRole `json:"roles"`
	} `json:"poster"`
	Time struct {
		CreatedDate         string  `json:"createdDate"`
		CreatedDateFormated string  `json:"createdDateFormated"`
		EditedDate          *string `json:"editedDate"`
		EditedDateFormated  *string `json:"editedDateFormated"`
		CreatedDateRel      string  `json:"createdDateRel"`
		EditedDateRel       *string `json:"editedDateRel"`
	} `json:"time"`
	Markdown     string  `json:"markdown"`
	Liked        bool    `json:"liked"`
	Disliked     bool    `json:"disliked"`
	Upvoted      bool    `json:"upvoted"`
	LikeCount    int     `json:"likeCount"`
	DislikeCount int     `json:"dislikeCount"`
	UpvoteCount  int     `json:"upvoteCount"`
	Signature    *string `json:"signature"`
	Blocked      bool    `json:"blocked"`
}

type postData struct {
	Category        string `json:"category"`
	CategoryWord    string `json:"categoryWord"`
	CategoryLink    string `json:"categoryLink"`
	PostID          int64  `json:"postId"`
	PostPage        int    `json:"postPage"`
	Rank            int    `json:"rank"`
	Title           string `json:"title"`
	Views           string `json:"views"`
	PostPageCount   int    `json:"postPageCount"`
	CollectionCount int    `json:"collectionCount"`
	Collected       bool   `json:"collected"`
	OP              struct {
		UID  int64  `json:"uid"`
		Name string `json:"name"`
	} `json:"op"`
	Locked   int         `json:"locked"`
	Award    int         `json:"award"`
	Comments []pdComment `json:"comments"`
}

type postPageData struct {
	Post        *Post
	Main        *contentView
	PagerTop    *pager
	PagerBottom *pager
	Comments    []contentView
}

type commentRow struct {
	ID, MemberID          int64
	Floor                 int
	Markdown, HTML        string
	CreatedAt             time.Time
	EditedAt              *time.Time
	EditedByName          *string
	Pinned, Hidden        bool
	Like, Dislike, Upvote int
	PosterName            string
	SigHTML               *string
	HideAll               bool
	Pending               bool
	hot                   bool
}

const commentSelect = `SELECT c.id, c.member_id, c.floor, c.markdown, c.html, c.created_at, c.edited_at, eb.name,
	c.pinned, c.hidden, c.like_count, c.dislike_count, c.upvote_count, m.name, m.signature_html, m.hide_all, c.pending
	FROM comments c JOIN members m ON m.id=c.member_id LEFT JOIN members eb ON eb.id=c.edited_by `

func (a *App) queryComments(ctx context.Context, sql string, args ...any) ([]commentRow, error) {
	rows, err := a.db.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []commentRow
	for rows.Next() {
		var c commentRow
		if err := rows.Scan(&c.ID, &c.MemberID, &c.Floor, &c.Markdown, &c.HTML, &c.CreatedAt, &c.EditedAt, &c.EditedByName,
			&c.Pinned, &c.Hidden, &c.Like, &c.Dislike, &c.Upvote, &c.PosterName, &c.SigHTML, &c.HideAll, &c.Pending); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

const hiddenHTML = "<p>该评论已被隐藏</p>\n"

// pendingHTML is shown above content that waits for review (author/admin only).
const pendingHTML = `<blockquote><p>⏳ 该内容正在审核中，仅作者和管理员可见</p></blockquote>` + "\n"

var tagRe = regexp.MustCompile(`<[^>]*>`)

func plainText(html string) string {
	s := tagRe.ReplaceAllString(html, "")
	s = template.HTMLEscapeString("") + s
	s = strings.NewReplacer("&lt;", "<", "&gt;", ">", "&amp;", "&", "&quot;", `"`, "&#39;", "'").Replace(s)
	return strings.Join(strings.Fields(s), "")
}

func (a *App) pagePost(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id, err1 := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	page, err2 := strconv.Atoi(chi.URLParam(r, "page"))
	notFound := func() {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.WriteHeader(404)
		w.Write([]byte("Not Found"))
	}
	if err1 != nil || err2 != nil || page < 1 {
		notFound()
		return
	}
	me := currentUser(r)
	post, err := a.loadPost(ctx, nil, id, false)
	if err != nil {
		a.serverError(w, err)
		return
	}
	if post == nil || post.Deleted || post.hiddenFrom(me) {
		notFound()
		return
	}
	cat := a.category(post.Category)
	if !canRead(me, post.Rank, post.MemberID, cat) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.WriteHeader(403)
		if me == nil {
			w.Write([]byte("请登录后查看"))
		} else {
			w.Write([]byte("你的等级不足以查看该帖子"))
		}
		return
	}
	pageCount := pageOfFloor(post.LastFloor)
	if page > pageCount {
		notFound()
		return
	}
	a.countView(ctx, r, post.ID)

	// gather comments in display order; pending replies are visible to
	// their author and to admins only ($4 = viewer id, -1 = admin, 0 = anonymous)
	var list []commentRow
	pend := ` AND (NOT c.pending OR c.member_id = $4 OR $4 = -1)`
	var viewer int64
	if me != nil {
		viewer = me.ID
		if me.Admin() {
			viewer = -1
		}
	}
	if page == 1 {
		head, err := a.queryComments(ctx, commentSelect+`WHERE c.post_id=$1 AND c.floor=0`, post.ID)
		if err != nil {
			a.serverError(w, err)
			return
		}
		list = append(list, head...)
		pinned, _ := a.queryComments(ctx, commentSelect+`WHERE c.post_id=$1 AND c.floor>0 AND c.pinned AND NOT c.deleted AND NOT c.pending ORDER BY c.floor`, post.ID)
		list = append(list, pinned...)
		if pageCount > 1 {
			hot, _ := a.queryComments(ctx, commentSelect+`WHERE c.post_id=$1 AND c.floor>0 AND NOT c.deleted AND NOT c.hidden
				AND NOT c.pinned AND NOT c.pending AND c.like_count>0 ORDER BY c.like_count DESC, c.floor ASC LIMIT 5`, post.ID)
			for i := range hot {
				hot[i].hot = true
			}
			list = append(list, hot...)
		}
	}
	from, to := (page-1)*commentsPerPage+1, page*commentsPerPage
	normal, err := a.queryComments(ctx, commentSelect+`WHERE c.post_id=$1 AND c.floor BETWEEN $2 AND $3 AND NOT c.deleted`+pend+` ORDER BY c.floor`, post.ID, from, to, viewer)
	if err != nil {
		a.serverError(w, err)
		return
	}
	shown := map[int64]bool{}
	for _, c := range list {
		shown[c.ID] = true
	}
	for _, c := range normal {
		if !shown[c.ID] { // hot/pinned floors are not repeated in place
			list = append(list, c)
		}
	}

	// viewer state
	reactions := map[int64]map[string]bool{}
	collected := false
	blocked := a.blockedSet(ctx, me)
	if me != nil && len(list) > 0 {
		ids := make([]int64, len(list))
		for i, c := range list {
			ids[i] = c.ID
		}
		rows, err := a.db.Query(ctx, `SELECT comment_id, kind FROM comment_reactions WHERE member_id=$1 AND comment_id=ANY($2)`, me.ID, ids)
		if err == nil {
			for rows.Next() {
				var cid int64
				var k string
				if rows.Scan(&cid, &k) == nil {
					if reactions[cid] == nil {
						reactions[cid] = map[string]bool{}
					}
					reactions[cid][k] = true
				}
			}
			rows.Close()
		}
		a.db.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM collections WHERE member_id=$1 AND post_id=$2)`, me.ID, post.ID).Scan(&collected)
	}
	memberIDs := []int64{}
	for _, c := range list {
		memberIDs = append(memberIDs, c.MemberID)
	}
	roles := a.rolesFor(ctx, memberIDs)

	var opName string
	a.db.QueryRow(ctx, `SELECT name FROM members WHERE id=$1`, post.MemberID).Scan(&opName)

	pd := &postData{
		Category: post.Category, CategoryLink: "/categories/" + post.Category,
		PostID: post.ID, PostPage: page, Rank: post.Rank, Title: post.Title,
		PostPageCount: pageCount, CollectionCount: post.CollectionCount, Collected: collected,
		Comments: []pdComment{},
	}
	pending, _ := a.rdb.HGet(ctx, "views:pending", itoa(post.ID)).Int64()
	pd.Views = itoa(post.Views + pending)
	if cat != nil {
		pd.CategoryWord = cat.CnText
	}
	pd.OP.UID, pd.OP.Name = post.MemberID, opName
	if post.Locked {
		pd.Locked = 1
	}
	if post.Award {
		pd.Award = 1
	}

	data := &postPageData{Post: post}
	description := ""
	for _, c := range list {
		cv := contentView{
			ID: c.ID, Floor: c.Floor, Blocked: blocked[c.MemberID],
			Poster:           posterView{ID: c.MemberID, Name: c.PosterName, Roles: roles[c.MemberID]},
			IsOP:             c.MemberID == post.MemberID,
			CreatedFormatted: fmtTime(c.CreatedAt), CreatedISO: isoTime(c.CreatedAt), CreatedRel: relTime(c.CreatedAt),
			Pinned: c.Pinned, Hot: c.hot,
			HTML: template.HTML(c.HTML),
		}
		md := c.Markdown
		if c.Pending {
			cv.HTML = template.HTML(pendingHTML) + cv.HTML
		}
		if c.Hidden || c.HideAll {
			cv.HTML = template.HTML(hiddenHTML)
			if me == nil || (!me.Admin() && me.ID != c.MemberID) {
				md = ""
			}
		}
		if c.SigHTML != nil && *c.SigHTML != "" {
			cv.Signature = template.HTML(*c.SigHTML)
		}
		if c.EditedAt != nil {
			cv.Edited = true
			cv.EditedFormatted, cv.EditedRel = fmtTime(*c.EditedAt), relTime(*c.EditedAt)
			cv.EditedBy = derefStr(c.EditedByName)
		}
		if c.Floor == 0 && cat != nil {
			cc := *cat
			cv.Category = &cc
		}
		if description == "" {
			description = truncRunes(plainText(string(cv.HTML)), 158)
		}

		var pc pdComment
		pc.CommentID, pc.Hot, pc.Pined, pc.FloorIndex = c.ID, c.hot, c.Pinned, c.Floor
		pc.Poster.Name, pc.Poster.UID = c.PosterName, c.MemberID
		pc.Poster.Avatar, pc.Poster.Profile = "/avatar/"+itoa(c.MemberID)+".png", "/space/"+itoa(c.MemberID)
		pc.Poster.IsOp = cv.IsOP
		if cv.IsOP {
			pc.Poster.Info = "楼主"
		}
		pc.Poster.IsMe = me != nil && me.ID == c.MemberID
		pc.Poster.Roles = []pdPosterRole{}
		for _, rl := range roles[c.MemberID] {
			pc.Poster.Roles = append(pc.Poster.Roles, pdPosterRole{Name: rl.Name, DisplayText: rl.DisplayText})
		}
		pc.Time.CreatedDate, pc.Time.CreatedDateFormated, pc.Time.CreatedDateRel = cv.CreatedISO, cv.CreatedFormatted, cv.CreatedRel
		if c.EditedAt != nil {
			iso := isoTime(*c.EditedAt)
			pc.Time.EditedDate, pc.Time.EditedDateFormated, pc.Time.EditedDateRel = &iso, &cv.EditedFormatted, &cv.EditedRel
		}
		pc.Markdown = md
		rs := reactions[c.ID]
		pc.Liked, pc.Disliked, pc.Upvoted = rs["like"], rs["dislike"], rs["upvote"]
		pc.LikeCount, pc.DislikeCount, pc.UpvoteCount = c.Like, c.Dislike, c.Upvote
		if cv.Signature != "" {
			s := string(cv.Signature)
			pc.Signature = &s
		}
		pc.Blocked = cv.Blocked
		pd.Comments = append(pd.Comments, pc)

		if c.Floor == 0 && page == 1 && data.Main == nil {
			cvc := cv
			data.Main = &cvc
		} else {
			data.Comments = append(data.Comments, cv)
		}
	}
	urlFor := func(n int) string { return "/post-" + itoa(post.ID) + "-" + itoa(n) }
	p := a.newPage(r, "post", post.Title)
	if pageCount > 1 {
		data.PagerTop = buildPager("post-top-pager", page, pageCount, p.Mobile, urlFor)
		data.PagerBottom = buildPager("post-bottom-pager", page, pageCount, p.Mobile, urlFor)
	}
	p.threeCol(a, r)
	p.L.EditorModules, p.L.Stardust, p.L.Vote = true, true, true
	if description != "" {
		p.Description = description
	}
	p.cfg.PostData = pd
	p.Data = data
	a.renderPage(w, r, "post", p)
}

// countView buffers a view in Redis (one per visitor per post per 10 min).
func (a *App) countView(ctx context.Context, r *http.Request, postID int64) {
	who := clientIP(r)
	if me := currentUser(r); me != nil {
		who = "u" + itoa(me.ID)
	}
	if set, _ := a.rdb.SetNX(ctx, "viewed:"+itoa(postID)+":"+who, 1, 10*time.Minute).Result(); set {
		a.rdb.HIncrBy(ctx, "views:pending", itoa(postID), 1)
	}
}

func (a *App) flushViews(ctx context.Context) {
	// rename atomically so increments during the flush are not lost
	tmp := "views:flushing:" + randHex(4)
	if err := a.rdb.Rename(ctx, "views:pending", tmp).Err(); err != nil {
		return
	}
	vals, err := a.rdb.HGetAll(ctx, tmp).Result()
	if err != nil {
		return
	}
	for k, v := range vals {
		id, _ := strconv.ParseInt(k, 10, 64)
		n, _ := strconv.ParseInt(v, 10, 64)
		if id > 0 && n > 0 {
			a.db.Exec(ctx, `UPDATE posts SET views=views+$2 WHERE id=$1`, id, n)
		}
	}
	a.rdb.Del(ctx, tmp)
}
