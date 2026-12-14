package app

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

const (
	maxTitleLen   = 128
	maxContentLen = 50000
)

var mentionRe = regexp.MustCompile(`<a href="/member\?t=([^"]+)">@`)

func extractMentions(html string) []string {
	seen := map[string]bool{}
	var out []string
	for _, m := range mentionRe.FindAllStringSubmatch(html, -1) {
		name, err := url.QueryUnescape(m[1])
		if err != nil {
			continue
		}
		k := strings.ToLower(name)
		if !seen[k] {
			seen[k] = true
			out = append(out, name)
		}
		if len(out) >= 10 {
			break
		}
	}
	return out
}

type userErr struct{ msg string }

func (e userErr) Error() string { return e.msg }

func uerr(msg string) error { return userErr{msg} }

// errMessage maps an error to a user-facing message.
func errMessage(err error, fallback string) string {
	var ue userErr
	switch {
	case errors.As(err, &ue):
		return ue.msg
	case errors.Is(err, errInsufficient):
		return "鸡腿不足"
	case errors.Is(err, errInsufficientStardust):
		return "星辰不足"
	}
	return fallback
}

func (a *App) checkCanWrite(me *Member) error {
	if me.Suspended() {
		return uerr("你已被禁言至 " + fmtTime(*me.SuspendedUntil))
	}
	return nil
}

func (a *App) renderContent(content string) (string, error) {
	if strings.TrimSpace(content) == "" {
		return "", uerr("内容不能为空")
	}
	if utf8.RuneCountInString(content) > maxContentLen {
		return "", uerr("内容过长")
	}
	html, err := a.md.Render(content)
	if err != nil {
		return "", uerr(err.Error())
	}
	return html, nil
}

// notify writes reply / @ notifications for a new comment (after commit).
func (a *App) notify(ctx context.Context, me *Member, post *Post, commentID int64, floor int, html string, isNewPost bool) {
	if !isNewPost && post.MemberID != me.ID && !a.isBlockedBy(ctx, post.MemberID, me.ID) {
		a.db.Exec(ctx, `INSERT INTO notifications (member_id, kind, comment_id, post_id, floor_id, commenter_id) VALUES ($1,'reply',$2,$3,$4,$5)`,
			post.MemberID, commentID, post.ID, floor, me.ID)
	}
	for _, name := range extractMentions(html) {
		var uid int64
		if a.db.QueryRow(ctx, `SELECT id FROM members WHERE lower(name)=lower($1)`, name).Scan(&uid) != nil || uid == me.ID {
			continue
		}
		if a.isBlockedBy(ctx, uid, me.ID) {
			continue
		}
		var exists bool
		a.db.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM notifications WHERE member_id=$1 AND kind='atme' AND comment_id=$2)`, uid, commentID).Scan(&exists)
		if !exists {
			a.db.Exec(ctx, `INSERT INTO notifications (member_id, kind, comment_id, post_id, floor_id, commenter_id) VALUES ($1,'atme',$2,$3,$4,$5)`,
				uid, commentID, post.ID, floor, me.ID)
		}
	}
}

func (a *App) isBlockedBy(ctx context.Context, owner, other int64) bool {
	var b bool
	a.db.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM block_list WHERE member_id=$1 AND blocked_id=$2)`, owner, other).Scan(&b)
	return b
}

func validRank(me *Member, rank int) bool {
	return rank == 0 || rank == 255 || (rank >= 1 && rank <= me.Rank())
}

func (a *App) apiNewDiscussion(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	me := currentUser(r)
	var body struct {
		Title    string  `json:"title"`
		Category string  `json:"category"`
		Rank     flexInt `json:"rank"`
		Content  string  `json:"content"`
	}
	if decodeJSON(r, &body) != nil {
		writeJSON(w, fail("请求格式错误"))
		return
	}
	if err := a.checkCanWrite(me); err != nil {
		writeJSON(w, fail(err.Error()))
		return
	}
	title := strings.TrimSpace(body.Title)
	if title == "" {
		writeJSON(w, fail("标题不能为空"))
		return
	}
	if utf8.RuneCountInString(title) > maxTitleLen {
		writeJSON(w, fail("标题过长"))
		return
	}
	cat := a.category(body.Category)
	if cat == nil || (cat.AdminOnly && !me.Admin()) {
		writeJSON(w, fail("请选择正确的板块"))
		return
	}
	rank := int(body.Rank.V)
	if !validRank(me, rank) {
		writeJSON(w, fail("阅读权限设置错误"))
		return
	}
	ip := clientIP(r)
	dec := a.checkContent(ctx, me, ip, "post", title, body.Content)
	if dec.Block != "" {
		writeJSON(w, fail(dec.Block))
		return
	}
	if res := a.moderateSync(ctx, me, "post", cat.CnText, title, dec.Content); res != nil {
		if res.Verdict == "reject" {
			a.logRisk(ctx, riskEvent{Kind: "ai_flag", Action: "block", MemberID: me.ID, IP: ip, TargetType: "post", Detail: res.Reason})
			writeJSON(w, fail("内容未通过审核：" + res.Reason))
			return
		}
		if res.Verdict == "review" {
			dec.Review = append(dec.Review, "AI 建议复核："+res.Reason)
		}
	}
	pending := len(dec.Review) > 0
	body.Content = dec.Content
	html, err := a.renderContent(body.Content)
	if err != nil {
		writeJSON(w, fail(err.Error()))
		return
	}
	var postID, commentID int64
	bonus := a.dailyTake(ctx, "post", me.ID, maxPostBonus)
	err = a.withTx(ctx, func(tx pgx.Tx) error {
		if cat.PostFee > 0 {
			if _, err := addCoin(ctx, tx, me.ID, -cat.PostFee, "发"+cat.CnText+"手续费", true); err != nil {
				return err
			}
		}
		if err := tx.QueryRow(ctx, `INSERT INTO posts (member_id, category, title, rank, last_commenter_id, pending)
			VALUES ($1,$2,$3,$4,$1,$5) RETURNING id`, me.ID, cat.Key, title, rank, pending).Scan(&postID); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `INSERT INTO comments (post_id, member_id, floor, markdown, html, pending, review_note, ip)
			VALUES ($1,$2,0,$3,$4,$5,NULLIF($6,''),$7) RETURNING id`,
			postID, me.ID, body.Content, html, pending, strings.Join(dec.Review, "；"), ip).Scan(&commentID); err != nil {
			return err
		}
		tx.Exec(ctx, `UPDATE members SET n_post=n_post+1 WHERE id=$1`, me.ID)
		if bonus {
			if _, err := addCoin(ctx, tx, me.ID, postBonus, "发帖奖励", false); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		if bonus {
			a.dailyGiveBack(ctx, "post", me.ID)
		}
		writeJSON(w, fail(errMessage(err, "发帖失败")))
		return
	}
	post := &Post{ID: postID, MemberID: me.ID}
	a.logEvents(ctx, dec, commentID)
	a.kickIndexer()
	if !pending {
		a.notify(ctx, me, post, commentID, 0, html, true)
		a.enqueueModeration(ctx, me, commentID)
	}
	writeJSON(w, obj{"success": true, "redirect": "/post-" + itoa(postID) + "-1", "redirectHash": ""})
}

func (a *App) apiNewComment(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	me := currentUser(r)
	var body struct {
		PostID  flexInt `json:"postId"`
		Content string  `json:"content"`
	}
	if decodeJSON(r, &body) != nil || !body.PostID.Valid {
		writeJSON(w, fail("请求格式错误"))
		return
	}
	if err := a.checkCanWrite(me); err != nil {
		writeJSON(w, fail(err.Error()))
		return
	}
	pre, _ := a.loadPost(ctx, nil, body.PostID.V, false)
	if pre == nil || pre.Deleted || pre.hiddenFrom(me) {
		writeJSON(w, fail("帖子不存在"))
		return
	}
	ip := clientIP(r)
	dec := a.checkContent(ctx, me, ip, "comment", "", body.Content)
	if dec.Block != "" {
		writeJSON(w, fail(dec.Block))
		return
	}
	catName := pre.Category
	if c := a.category(pre.Category); c != nil {
		catName = c.CnText
	}
	if res := a.moderateSync(ctx, me, "comment", catName, "", dec.Content); res != nil {
		if res.Verdict == "reject" {
			a.logRisk(ctx, riskEvent{Kind: "ai_flag", Action: "block", MemberID: me.ID, IP: ip, TargetType: "comment", Detail: res.Reason})
			writeJSON(w, fail("内容未通过审核：" + res.Reason))
			return
		}
		if res.Verdict == "review" {
			dec.Review = append(dec.Review, "AI 建议复核："+res.Reason)
		}
	}
	pending := len(dec.Review) > 0
	body.Content = dec.Content
	html, err := a.renderContent(body.Content)
	if err != nil {
		writeJSON(w, fail(err.Error()))
		return
	}
	var post *Post
	var commentID int64
	var floor int
	bonus := a.dailyTake(ctx, "comment", me.ID, maxCommentBonus)
	err = a.withTx(ctx, func(tx pgx.Tx) error {
		var err error
		post, err = a.loadPost(ctx, tx, body.PostID.V, true)
		if err != nil {
			return err
		}
		if post == nil || post.Deleted || post.hiddenFrom(me) {
			return uerr("帖子不存在")
		}
		if !canRead(me, post.Rank, post.MemberID, a.category(post.Category)) {
			return uerr("你没有权限评论该帖子")
		}
		if post.Locked && !me.Admin() {
			return uerr("只读帖子无法评论")
		}
		floor = post.NextFloor
		if err := tx.QueryRow(ctx, `INSERT INTO comments (post_id, member_id, floor, markdown, html, pending, review_note, ip)
			VALUES ($1,$2,$3,$4,$5,$6,NULLIF($7,''),$8) RETURNING id`,
			post.ID, me.ID, floor, body.Content, html, pending, strings.Join(dec.Review, "；"), ip).Scan(&commentID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE posts SET next_floor=next_floor+1, comment_count=comment_count+1, last_comment_at=now(),
			last_commenter_id=$2, last_floor=$3 WHERE id=$1`, post.ID, me.ID, floor); err != nil {
			return err
		}
		tx.Exec(ctx, `UPDATE members SET n_comment=n_comment+1 WHERE id=$1`, me.ID)
		if bonus {
			if _, err := addCoin(ctx, tx, me.ID, commentBonus, "回帖奖励", false); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		if bonus {
			a.dailyGiveBack(ctx, "comment", me.ID)
		}
		writeJSON(w, fail(errMessage(err, "评论失败")))
		return
	}
	a.logEvents(ctx, dec, commentID)
	a.kickIndexer()
	if !pending {
		a.notify(ctx, me, post, commentID, floor, html, false)
		a.enqueueModeration(ctx, me, commentID)
	}
	writeJSON(w, obj{"success": true, "redirect": fmt.Sprintf("/post-%d-%d", post.ID, pageOfFloor(floor)), "redirectHash": "#" + itoa(floor)})
}

func (a *App) apiEditDiscussion(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	me := currentUser(r)
	var body struct {
		PostID  flexInt `json:"postId"`
		Title   string  `json:"title"`
		Rank    flexInt `json:"rank"`
		Content string  `json:"content"`
	}
	if decodeJSON(r, &body) != nil || !body.PostID.Valid {
		writeJSON(w, fail("请求格式错误"))
		return
	}
	if err := a.checkCanWrite(me); err != nil {
		writeJSON(w, fail(err.Error()))
		return
	}
	title := strings.TrimSpace(body.Title)
	if title == "" {
		writeJSON(w, fail("标题不能为空"))
		return
	}
	if utf8.RuneCountInString(title) > maxTitleLen {
		writeJSON(w, fail("标题过长"))
		return
	}
	ip := clientIP(r)
	dec := a.checkWords(ctx, me, ip, "post", title, body.Content)
	if dec.Block != "" {
		writeJSON(w, fail(dec.Block))
		return
	}
	body.Content = dec.Content
	html, err := a.renderContent(body.Content)
	if err != nil {
		writeJSON(w, fail(err.Error()))
		return
	}
	rank := int(body.Rank.V)
	var commentID int64
	err = a.withTx(ctx, func(tx pgx.Tx) error {
		post, err := a.loadPost(ctx, tx, body.PostID.V, true)
		if err != nil {
			return err
		}
		if post == nil || post.Deleted {
			return uerr("帖子不存在")
		}
		if post.MemberID != me.ID && !me.Admin() {
			return uerr("你没有权限编辑该帖子")
		}
		if post.Locked && !me.Admin() {
			return uerr("只读帖子无法修改")
		}
		if !body.Rank.Valid {
			rank = post.Rank
		}
		if rank != post.Rank && !validRank(me, rank) && !me.Admin() {
			return uerr("阅读权限设置错误")
		}
		if rank == 255 && post.Rank != 255 && !me.Admin() {
			if _, err := addCoin(ctx, tx, me.ID, -privateFee, "帖子设为私有手续费", true); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE posts SET title=$2, rank=$3, updated_at=now(), search_vec=NULL WHERE id=$1`, post.ID, title, rank); err != nil {
			return err
		}
		return tx.QueryRow(ctx, `UPDATE comments SET markdown=$2, html=$3, edited_at=now(), edited_by=$4, search_vec=NULL WHERE post_id=$1 AND floor=0 RETURNING id`,
			post.ID, body.Content, html, me.ID).Scan(&commentID)
	})
	if err != nil {
		writeJSON(w, fail(errMessage(err, "编辑失败")))
		return
	}
	a.logEvents(ctx, dec, commentID)
	a.kickIndexer()
	if len(dec.Review) > 0 {
		a.flagPending(ctx, commentID, body.PostID.V, 0, "编辑后"+strings.Join(dec.Review, "；"))
	} else {
		a.enqueueModeration(ctx, me, commentID)
	}
	writeJSON(w, ok(nil))
}

func (a *App) apiEditComment(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	me := currentUser(r)
	var body struct {
		CommentID flexInt `json:"commentId"`
		Content   string  `json:"content"`
	}
	if decodeJSON(r, &body) != nil || !body.CommentID.Valid {
		writeJSON(w, fail("请求格式错误"))
		return
	}
	if err := a.checkCanWrite(me); err != nil {
		writeJSON(w, fail(err.Error()))
		return
	}
	ip := clientIP(r)
	dec := a.checkWords(ctx, me, ip, "comment", "", body.Content)
	if dec.Block != "" {
		writeJSON(w, fail(dec.Block))
		return
	}
	body.Content = dec.Content
	html, err := a.renderContent(body.Content)
	if err != nil {
		writeJSON(w, fail(err.Error()))
		return
	}
	var post *Post
	var floor int
	err = a.withTx(ctx, func(tx pgx.Tx) error {
		var author, postID int64
		var deleted bool
		if err := tx.QueryRow(ctx, `SELECT member_id, post_id, floor, deleted FROM comments WHERE id=$1 FOR UPDATE`, body.CommentID.V).
			Scan(&author, &postID, &floor, &deleted); err != nil || deleted {
			return uerr("评论不存在")
		}
		if author != me.ID && !me.Admin() {
			return uerr("你没有权限编辑该评论")
		}
		var err error
		post, err = a.loadPost(ctx, tx, postID, false)
		if err != nil || post == nil || post.Deleted {
			return uerr("帖子不存在")
		}
		if post.Locked && !me.Admin() {
			return uerr("只读帖子无法修改")
		}
		_, err = tx.Exec(ctx, `UPDATE comments SET markdown=$2, html=$3, edited_at=now(), edited_by=$4, search_vec=NULL WHERE id=$1`,
			body.CommentID.V, body.Content, html, me.ID)
		if err == nil && floor == 0 {
			_, err = tx.Exec(ctx, `UPDATE posts SET search_vec=NULL WHERE id=$1`, post.ID)
		}
		return err
	})
	if err != nil {
		writeJSON(w, fail(errMessage(err, "编辑失败")))
		return
	}
	a.logEvents(ctx, dec, body.CommentID.V)
	a.kickIndexer()
	if len(dec.Review) > 0 {
		a.flagPending(ctx, body.CommentID.V, post.ID, floor, "编辑后"+strings.Join(dec.Review, "；"))
	} else {
		a.notify(ctx, me, post, body.CommentID.V, floor, html, true)
		a.enqueueModeration(ctx, me, body.CommentID.V)
	}
	writeJSON(w, ok(nil))
}

func (a *App) apiPinComment(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	me := currentUser(r)
	var body struct {
		CommentID flexInt `json:"commentId"`
		Action    string  `json:"action"`
	}
	if decodeJSON(r, &body) != nil || !body.CommentID.Valid {
		writeJSON(w, fail("请求格式错误"))
		return
	}
	var floor int
	var postID int64
	err := a.withTx(ctx, func(tx pgx.Tx) error {
		var pinned, deleted bool
		if err := tx.QueryRow(ctx, `SELECT post_id, floor, pinned, deleted FROM comments WHERE id=$1 FOR UPDATE`, body.CommentID.V).
			Scan(&postID, &floor, &pinned, &deleted); err != nil || deleted {
			return uerr("评论不存在")
		}
		if floor == 0 {
			return uerr("不能置顶主楼")
		}
		var op int64
		tx.QueryRow(ctx, `SELECT member_id FROM posts WHERE id=$1`, postID).Scan(&op)
		if op != me.ID {
			return uerr("只有楼主可以置顶评论")
		}
		switch body.Action {
		case "add":
			if pinned {
				return uerr("该评论已置顶")
			}
			if _, err := addCoin(ctx, tx, me.ID, -pinCost, "置顶评论", true); err != nil {
				return err
			}
			_, err := tx.Exec(ctx, `UPDATE comments SET pinned=true WHERE id=$1`, body.CommentID.V)
			return err
		case "remove":
			if !pinned {
				return uerr("该评论未置顶")
			}
			_, err := tx.Exec(ctx, `UPDATE comments SET pinned=false WHERE id=$1`, body.CommentID.V)
			return err
		}
		return uerr("未知操作")
	})
	if err != nil {
		writeJSON(w, fail(errMessage(err, "操作失败")))
		return
	}
	msg := "added"
	if body.Action == "remove" {
		msg = "removed"
	}
	writeJSON(w, obj{"success": true, "message": msg, "floorIndex": floor, "postId": postID})
}

func (a *App) apiListCategories(w http.ResponseWriter, r *http.Request) {
	list := []obj{}
	for _, c := range a.visibleCategories(currentUser(r)) {
		list = append(list, obj{"key": c.Key, "cn_text": c.CnText, "icon": c.Icon, "description": c.Description,
			"showInNav": c.ShowInNav, "adminOnly": c.AdminOnly, "customizable": c.Customizable, "showInIndex": c.ShowInIndex})
	}
	writeJSON(w, obj{"success": true, "data": list})
}

func queryInt(r *http.Request, key string, def int) int {
	n, err := strconv.Atoi(r.URL.Query().Get(key))
	if err != nil {
		return def
	}
	return n
}

func (a *App) apiListDiscussions(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	me := currentUser(r)
	uid := int64(queryInt(r, "uid", 0))
	page := queryInt(r, "page", 1)
	if page < 1 {
		page = 1
	}
	args := []any{uid}
	vis := visibilitySQL(me, &args)
	args = append(args, spacePageSize, (page-1)*spacePageSize)
	rows, err := a.db.Query(ctx, fmt.Sprintf(`SELECT p.id, p.title, p.rank, c.id, m.id, m.name FROM posts p
		JOIN comments c ON c.post_id=p.id AND c.floor=0 JOIN members m ON m.id=p.member_id
		WHERE p.member_id=$1 AND NOT p.deleted %s ORDER BY p.id DESC LIMIT $%d OFFSET $%d`, vis, len(args)-1, len(args)), args...)
	if err != nil {
		writeJSON(w, fail("获取失败"))
		return
	}
	defer rows.Close()
	list := []obj{}
	for rows.Next() {
		var id, cid, mid int64
		var title, mname string
		var rank int
		if rows.Scan(&id, &title, &rank, &cid, &mid, &mname) == nil {
			o := obj{"post_id": id, "title": title, "rank": rank}
			if me.Admin() {
				o["first_comment_id"], o["first_comment_member_id"], o["first_comment_member_name"] = cid, mid, mname
			}
			list = append(list, o)
		}
	}
	writeJSON(w, obj{"success": true, "discussions": list})
}

func excerpt(md string, n int) string {
	s := strings.Join(strings.Fields(md), " ")
	if utf8.RuneCountInString(s) > n {
		return truncRunes(s, n) + " ..."
	}
	return s
}

type spaceComment struct {
	PostID int64
	Title  string
	Rank   int
	Floor  int
	Text   string
}

// memberComments lists a member's replies, newest first; limit+1 rows tell
// the caller whether there is another page.
func (a *App) memberComments(ctx context.Context, me *Member, uid int64, page, limit int) ([]spaceComment, error) {
	args := []any{uid}
	vis := visibilitySQL(me, &args)
	if me == nil || (me.ID != uid && !me.Admin()) {
		vis += ` AND NOT c.pending`
	}
	args = append(args, limit, (page-1)*spacePageSize)
	rows, err := a.db.Query(ctx, fmt.Sprintf(`SELECT p.id, p.title, p.rank, c.floor, c.markdown, c.hidden FROM comments c
		JOIN posts p ON p.id=c.post_id WHERE c.member_id=$1 AND c.floor>0 AND NOT c.deleted AND NOT p.deleted %s
		ORDER BY c.id DESC LIMIT $%d OFFSET $%d`, vis, len(args)-1, len(args)), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []spaceComment{}
	for rows.Next() {
		var c spaceComment
		var md string
		var hidden bool
		if rows.Scan(&c.PostID, &c.Title, &c.Rank, &c.Floor, &md, &hidden) == nil {
			if !hidden {
				c.Text = a.commentSnippet(md, 80)
			}
			list = append(list, c)
		}
	}
	return list, rows.Err()
}

var nsappTextRe = regexp.MustCompile(`nsapp://([a-z-]+)\S*`)

// commentSnippet is the plain-text start of a reply, for lists.
func (a *App) commentSnippet(md string, n int) string {
	h, err := a.md.Render(md)
	if err != nil {
		return excerpt(md, n)
	}
	s := nsappTextRe.ReplaceAllStringFunc(snippetText(h), func(m string) string {
		switch nsappTextRe.FindStringSubmatch(m)[1] {
		case "vote":
			return "[投票]"
		case "stardust-receive":
			return "[星辰请求]"
		}
		return ""
	})
	s = strings.Join(strings.Fields(s), " ")
	if utf8.RuneCountInString(s) > n {
		s = truncRunes(s, n) + "…"
	}
	return s
}

func (a *App) apiListComments(w http.ResponseWriter, r *http.Request) {
	uid := int64(queryInt(r, "uid", 0))
	page := queryInt(r, "page", 1)
	if page < 1 {
		page = 1
	}
	cs, err := a.memberComments(r.Context(), currentUser(r), uid, page, spacePageSize)
	if err != nil {
		writeJSON(w, fail("获取失败"))
		return
	}
	list := []obj{}
	for _, c := range cs {
		list = append(list, obj{"post_id": c.PostID, "title": c.Title, "rank": c.Rank, "floor_id": c.Floor, "text": c.Text})
	}
	writeJSON(w, obj{"success": true, "comments": list})
}

func (a *App) apiFloorData(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	q := r.URL.Query()
	postID, err := strconv.ParseInt(q.Get("postId"), 10, 64)
	if err != nil {
		writeJSON(w, fail("wrong postId"))
		return
	}
	ms, err := strconv.ParseInt(q.Get("time"), 10, 64)
	if err != nil || ms <= 0 || ms > time.Now().UnixMilli() {
		writeJSON(w, fail("wrong timestamp"))
		return
	}
	post, err := a.loadPost(ctx, nil, postID, false)
	if err != nil || post == nil || post.Deleted || post.hiddenFrom(currentUser(r)) || !canRead(currentUser(r), post.Rank, post.MemberID, a.category(post.Category)) {
		writeJSON(w, fail("帖子不存在"))
		return
	}
	rows, err := a.db.Query(ctx, `SELECT c.floor, c.member_id, m.name FROM comments c JOIN members m ON m.id=c.member_id
		WHERE c.post_id=$1 AND c.created_at <= $2 AND NOT c.deleted ORDER BY c.floor`, postID, time.UnixMilli(ms))
	if err != nil {
		writeJSON(w, fail("获取楼层信息失败"))
		return
	}
	defer rows.Close()
	list := []obj{}
	for rows.Next() {
		var floor int
		var mid int64
		var name string
		if rows.Scan(&floor, &mid, &name) == nil {
			list = append(list, obj{"floor_id": floor, "member_id": mid, "member_name": name})
		}
	}
	writeJSON(w, obj{"success": true, "data": list})
}
