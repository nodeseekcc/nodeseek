package app

import (
	"context"
	"encoding/json"
	"fmt"
	"html/template"
	"net"
	"net/http"
	"os"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
)

// Admin console (/control). The page is a standalone single-page app
// (/static/admin/*); everything under /api/admin/control is admin-only.

var adminShell = template.Must(template.New("admin").Parse(`<!DOCTYPE html>
<html lang="zh-CN"><head><meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<meta name="robots" content="noindex">
<title>{{.Site}} · 管理后台</title>
<link rel="icon" href="/favicon.ico">
<link rel="stylesheet" href="/static/admin/admin.css?v={{.V}}">
</head><body>
<div id="app" data-site="{{.Site}}" data-user="{{.User}}" data-uid="{{.UID}}" data-creater="{{.Creater}}"></div>
<script src="/static/admin/admin.js?v={{.V}}"></script>
</body></html>`))

func (a *App) pageControl(w http.ResponseWriter, r *http.Request) {
	me := currentUser(r)
	if !me.Admin() {
		http.Redirect(w, r, "/", http.StatusFound)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	adminShell.Execute(w, map[string]any{
		"Site": a.cfg.SiteName, "User": me.Name, "UID": me.ID, "Creater": me.HasRole("creater"),
		"V": a.started.Unix(),
	})
}

func (a *App) controlRoutes(r chi.Router) {
	g := func(path string, h http.HandlerFunc) { r.Get(path, a.admin(h)) }
	p := func(path string, h http.HandlerFunc) { r.Post(path, a.admin(h)) }
	d := func(path string, h http.HandlerFunc) { r.Delete(path, a.admin(h)) }

	g("/dashboard", a.adDashboard)
	g("/badges", a.adBadges)

	g("/posts", a.adPosts)
	g("/posts/{id}", a.adPostDetail)
	p("/posts/{id}", a.adPostEdit)
	p("/posts/{id}/summary", a.adPostSummary)
	p("/posts-bulk", a.adPostsBulk)

	g("/reports", a.adReports)
	p("/reports-bulk", a.adReportsBulk)
	p("/reports/{id}/ai", a.adReportAI)

	g("/comments", a.adComments)
	p("/comments-bulk", a.adCommentsBulk)

	g("/members", a.adMembers)
	g("/members/{id}", a.adMemberDetail)
	p("/members/{id}/action", a.adMemberAction)

	g("/risk/config", a.adRiskConfigGet)
	p("/risk/config", a.adRiskConfigSet)
	g("/risk/words", a.adWords)
	p("/risk/words", a.adWordSave)
	p("/risk/words-import", a.adWordsImport)
	d("/risk/words/{id}", a.adWordDelete)
	g("/risk/ip-bans", a.adIPBans)
	p("/risk/ip-bans", a.adIPBanSave)
	d("/risk/ip-bans/{id}", a.adIPBanDelete)
	g("/risk/events", a.adRiskEvents)

	g("/ai/config", a.adAIConfigGet)
	p("/ai/config", a.adAIConfigSet)
	p("/ai/test", a.adAITest)
	g("/ai/logs", a.adAILogs)

	g("/logs", a.adAdminLogs)

	for _, res := range controlResources {
		res := res
		g("/"+res.path, a.apiResourceList(res))
		p("/"+res.path, a.apiResourceSave(res))
		d("/"+res.path+"/{id}", a.apiResourceDelete(res))
	}
	g("/settings", a.apiSettingsGet)
	p("/settings", a.apiSettingsSet)
}

// ---- helpers ---------------------------------------------------------------

// audit records an admin action.
func (a *App) audit(r *http.Request, action, target, detail string) {
	me := currentUser(r)
	if me == nil {
		return
	}
	a.db.Exec(context.WithoutCancel(r.Context()), `INSERT INTO admin_logs (admin_id, action, target, detail, ip) VALUES ($1,$2,$3,$4,$5)`,
		me.ID, action, truncRunes(target, 200), truncRunes(detail, 1000), clientIP(r))
}

// queryObjs runs a query and returns each row as a column-name keyed object.
func (a *App) queryObjs(ctx context.Context, sql string, args ...any) ([]obj, error) {
	rows, err := a.db.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	fields := rows.FieldDescriptions()
	out := []obj{}
	for rows.Next() {
		vals, err := rows.Values()
		if err != nil {
			return nil, err
		}
		o := obj{}
		for i, f := range fields {
			o[f.Name] = vals[i]
		}
		out = append(out, o)
	}
	return out, rows.Err()
}

func pageArgs(r *http.Request, def, max int) (page, size int) {
	page, size = queryInt(r, "page", 1), queryInt(r, "size", def)
	if page < 1 {
		page = 1
	}
	if size < 1 || size > max {
		size = def
	}
	return
}

// sqlBuilder accumulates WHERE conditions with numbered arguments.
type sqlBuilder struct {
	where []string
	args  []any
}

func (b *sqlBuilder) arg(v any) string {
	b.args = append(b.args, v)
	return "$" + strconv.Itoa(len(b.args))
}

func (b *sqlBuilder) add(cond string, vals ...any) {
	for _, v := range vals {
		cond = strings.Replace(cond, "?", b.arg(v), 1)
	}
	b.where = append(b.where, cond)
}

func (b *sqlBuilder) sql() string {
	if len(b.where) == 0 {
		return ""
	}
	return " WHERE " + strings.Join(b.where, " AND ")
}

func (b *sqlBuilder) limit(page, size int) string {
	return " LIMIT " + b.arg(size) + " OFFSET " + b.arg((page-1)*size)
}

// memberRef resolves "123" or "name" to a member id (0 if unknown).
func (a *App) memberRef(ctx context.Context, s string) int64 {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0
	}
	if id, err := strconv.ParseInt(s, 10, 64); err == nil {
		return id
	}
	var id int64
	a.db.QueryRow(ctx, `SELECT id FROM members WHERE lower(name)=lower($1)`, s).Scan(&id)
	if id == 0 {
		return -1
	}
	return id
}

func listJSON(w http.ResponseWriter, list []obj, total int, extra obj) {
	out := obj{"success": true, "data": list, "total": total}
	for k, v := range extra {
		out[k] = v
	}
	writeJSON(w, out)
}

func htmlExcerpt(html string, n int) string { return truncRunes(plainText(html), n) }

func todayStart() time.Time {
	t := time.Now().In(cst)
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, cst)
}

// ---- dashboard -------------------------------------------------------------------

func (a *App) adBadges(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var pending, risk, reports int
	a.db.QueryRow(ctx, `SELECT (SELECT count(*) FROM comments WHERE pending AND NOT deleted),
		(SELECT count(*) FROM risk_events WHERE created_at > now()-interval '24 hours'),
		(SELECT count(*) FROM report_cases WHERE status='open')`).Scan(&pending, &risk, &reports)
	writeJSON(w, obj{"success": true, "data": obj{"pending": pending, "risk24h": risk, "reports": reports}})
}

func (a *App) adDashboard(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	start := todayStart()
	totals := obj{}
	var members, posts, comments, pending, risk24, ai24, aiErr24, unindexed, reportsOpen, reportsAI int
	a.db.QueryRow(ctx, `SELECT
		(SELECT count(*) FROM members),
		(SELECT count(*) FROM posts WHERE NOT deleted),
		(SELECT count(*) FROM comments WHERE floor>0 AND NOT deleted),
		(SELECT count(*) FROM comments WHERE pending AND NOT deleted),
		(SELECT count(*) FROM risk_events WHERE created_at > now()-interval '24 hours'),
		(SELECT count(*) FROM ai_logs WHERE created_at > now()-interval '24 hours'),
		(SELECT count(*) FROM ai_logs WHERE created_at > now()-interval '24 hours' AND status<>'ok'),
		(SELECT count(*) FROM posts WHERE search_vec IS NULL) + (SELECT count(*) FROM comments WHERE search_vec IS NULL),
		(SELECT count(*) FROM report_cases WHERE status='open'),
		(SELECT count(*) FROM report_cases WHERE status='ai_closed')`).
		Scan(&members, &posts, &comments, &pending, &risk24, &ai24, &aiErr24, &unindexed, &reportsOpen, &reportsAI)
	totals["members"], totals["posts"], totals["comments"], totals["pending"] = members, posts, comments, pending
	totals["risk24h"], totals["ai24h"], totals["aiErrors24h"] = risk24, ai24, aiErr24
	totals["reportsOpen"], totals["reportsAI"] = reportsOpen, reportsAI

	today := obj{}
	var tm, tp, tc, ts, ta int
	a.db.QueryRow(ctx, `SELECT
		(SELECT count(*) FROM members WHERE created_at >= $1),
		(SELECT count(*) FROM posts WHERE created_at >= $1),
		(SELECT count(*) FROM comments WHERE floor>0 AND created_at >= $1),
		(SELECT count(DISTINCT member_id) FROM signin_history WHERE created_at >= $1),
		(SELECT count(*) FROM attendance WHERE day_id=$2)`, start, dayID(time.Now())).Scan(&tm, &tp, &tc, &ts, &ta)
	today["members"], today["posts"], today["comments"], today["signins"], today["attendance"] = tm, tp, tc, ts, ta

	// 30-day trend (CST days)
	days := 30
	from := start.AddDate(0, 0, -(days - 1))
	series := map[string]map[string]int{}
	for _, q := range []struct{ name, sql string }{
		{"members", `SELECT to_char(created_at AT TIME ZONE 'Asia/Shanghai','YYYY-MM-DD'), count(*) FROM members WHERE created_at >= $1 GROUP BY 1`},
		{"posts", `SELECT to_char(created_at AT TIME ZONE 'Asia/Shanghai','YYYY-MM-DD'), count(*) FROM posts WHERE created_at >= $1 GROUP BY 1`},
		{"comments", `SELECT to_char(created_at AT TIME ZONE 'Asia/Shanghai','YYYY-MM-DD'), count(*) FROM comments WHERE floor>0 AND created_at >= $1 GROUP BY 1`},
		{"risk", `SELECT to_char(created_at AT TIME ZONE 'Asia/Shanghai','YYYY-MM-DD'), count(*) FROM risk_events WHERE created_at >= $1 GROUP BY 1`},
	} {
		series[q.name] = map[string]int{}
		rows, err := a.db.Query(ctx, q.sql, from)
		if err != nil {
			continue
		}
		for rows.Next() {
			var day string
			var n int
			if rows.Scan(&day, &n) == nil {
				series[q.name][day] = n
			}
		}
		rows.Close()
	}
	trend := []obj{}
	for i := 0; i < days; i++ {
		day := from.AddDate(0, 0, i).Format("2006-01-02")
		trend = append(trend, obj{"day": day, "members": series["members"][day], "posts": series["posts"][day],
			"comments": series["comments"][day], "risk": series["risk"][day]})
	}

	cats, _ := a.queryObjs(ctx, `SELECT c.key, c.cn_text AS name, count(p.id) AS count FROM categories c
		LEFT JOIN posts p ON p.category=c.key AND NOT p.deleted GROUP BY c.key, c.cn_text, c.sort ORDER BY count(p.id) DESC, c.sort`)
	recentMembers, _ := a.queryObjs(ctx, `SELECT id, name, created_at, register_ip FROM members ORDER BY id DESC LIMIT 6`)
	recentRisk, _ := a.queryObjs(ctx, `SELECT e.id, e.kind, e.action, e.member_id, m.name AS member_name, e.ip, e.detail, e.created_at
		FROM risk_events e LEFT JOIN members m ON m.id=e.member_id ORDER BY e.id DESC LIMIT 8`)
	hotPosts, _ := a.queryObjs(ctx, `SELECT id, title, views, comment_count FROM posts WHERE NOT deleted AND created_at > now()-interval '7 days'
		ORDER BY comment_count DESC, views DESC LIMIT 6`)

	var dbSize int64
	a.db.QueryRow(ctx, `SELECT pg_database_size(current_database())`).Scan(&dbSize)
	redisMem := ""
	if info, err := a.rdb.Info(ctx, "memory").Result(); err == nil {
		for _, line := range strings.Split(info, "\n") {
			if strings.HasPrefix(line, "used_memory_human:") {
				redisMem = strings.TrimSpace(strings.TrimPrefix(line, "used_memory_human:"))
			}
		}
	}
	queue, _ := a.rdb.LLen(ctx, "ai:moderate").Result()
	rq, _ := a.rdb.LLen(ctx, "ai:report").Result()
	queue += rq
	aiCfg := a.aiConfig(ctx)
	system := obj{
		"go": runtime.Version(), "uptime": int(time.Since(a.started).Seconds()), "dbSize": dbSize, "redisMemory": redisMem,
		"unindexed": unindexed, "aiQueue": queue, "aiEnabled": aiCfg.Enabled, "aiModel": aiCfg.Model, "aiProvider": aiCfg.Provider,
		"moderation": aiCfg.Enabled && aiCfg.Moderation.Enabled,
	}
	writeJSON(w, obj{"success": true, "data": obj{"totals": totals, "today": today, "trend": trend, "categories": cats,
		"recentMembers": recentMembers, "recentRisk": recentRisk, "hotPosts": hotPosts, "system": system}})
}

// ---- posts -------------------------------------------------------------------------

func (a *App) adPosts(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	qs := r.URL.Query()
	page, size := pageArgs(r, 20, 100)
	b := &sqlBuilder{}
	kw := strings.TrimSpace(qs.Get("q"))
	order := " ORDER BY p.last_comment_at DESC, p.id DESC"
	if kw != "" {
		if id, err := strconv.ParseInt(strings.TrimPrefix(kw, "#"), 10, 64); err == nil {
			b.add("p.id = ?", id)
		} else if tsq := searchQuery(kw); tsq != "" {
			b.add("p.search_vec @@ ?::tsquery", tsq)
			order = " ORDER BY ts_rank_cd(p.search_vec, $" + strconv.Itoa(len(b.args)) + "::tsquery) DESC, p.id DESC"
		} else {
			b.add("false")
		}
	}
	if c := qs.Get("category"); c != "" {
		b.add("p.category = ?", c)
	}
	if uid := a.memberRef(ctx, qs.Get("author")); uid != 0 {
		b.add("p.member_id = ?", uid)
	}
	switch qs.Get("status") {
	case "normal":
		b.add("NOT p.deleted AND NOT p.pending")
	case "pending":
		b.add("p.pending AND NOT p.deleted")
	case "deleted":
		b.add("p.deleted")
	case "pinned":
		b.add("p.pinned AND NOT p.deleted")
	case "locked":
		b.add("p.locked AND NOT p.deleted")
	case "award":
		b.add("p.award AND NOT p.deleted")
	case "rotate":
		b.add("p.rotate AND NOT p.deleted")
	}
	switch qs.Get("sort") {
	case "new":
		order = " ORDER BY p.id DESC"
	case "reply":
		order = " ORDER BY p.last_comment_at DESC, p.id DESC"
	case "views":
		order = " ORDER BY p.views DESC, p.id DESC"
	case "comments":
		order = " ORDER BY p.comment_count DESC, p.id DESC"
	}
	where := b.sql()
	var total int
	a.db.QueryRow(ctx, `SELECT count(*) FROM posts p`+where, b.args...).Scan(&total)
	list, err := a.queryObjs(ctx, `SELECT p.id, p.title, p.category, COALESCE(c.cn_text, p.category) AS category_name, p.member_id, m.name AS member_name,
		p.views, p.comment_count, p.created_at, p.last_comment_at, p.pinned, p.locked, p.award, p.rotate, p.deleted, p.pending, p.rank,
		p.ai_summary IS NOT NULL AS has_summary
		FROM posts p JOIN members m ON m.id=p.member_id LEFT JOIN categories c ON c.key=p.category`+where+order+b.limit(page, size), b.args...)
	if err != nil {
		writeJSON(w, fail("查询失败："+err.Error()))
		return
	}
	listJSON(w, list, total, obj{"terms": highlightTerms(kw)})
}

func (a *App) adPostDetail(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id, _ := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	rows, err := a.queryObjs(ctx, `SELECT p.id, p.title, p.category, p.member_id, m.name AS member_name, p.views, p.comment_count, p.created_at,
		p.updated_at, p.last_comment_at, p.pinned, p.locked, p.award, p.rotate, p.deleted, p.pending, p.rank, p.collection_count,
		p.ai_summary, p.ai_summary_at, c.id AS comment_id, c.html, c.markdown, c.review_note, c.ip
		FROM posts p JOIN members m ON m.id=p.member_id LEFT JOIN comments c ON c.post_id=p.id AND c.floor=0 WHERE p.id=$1`, id)
	if err != nil || len(rows) == 0 {
		writeJSON(w, fail("帖子不存在"))
		return
	}
	post := rows[0]
	if s, ok := post["ai_summary"].(string); ok && s != "" {
		var sum any
		if json.Unmarshal([]byte(s), &sum) == nil {
			post["ai_summary"] = sum
		}
	}
	replies, _ := a.queryObjs(ctx, `SELECT c.id, c.floor, c.member_id, m.name AS member_name, c.html, c.created_at, c.hidden, c.deleted, c.pending,
		c.like_count, c.review_note FROM comments c JOIN members m ON m.id=c.member_id WHERE c.post_id=$1 AND c.floor>0 ORDER BY c.floor DESC LIMIT 30`, id)
	for _, c := range replies {
		c["excerpt"] = htmlExcerpt(fmt.Sprint(c["html"]), 200)
		delete(c, "html")
	}
	writeJSON(w, obj{"success": true, "data": obj{"post": post, "replies": replies}})
}

func (a *App) adPostEdit(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id, _ := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	var body struct {
		Title    *string `json:"title"`
		Category *string `json:"category"`
		Rank     *int    `json:"rank"`
	}
	if decodeJSON(r, &body) != nil {
		writeJSON(w, fail("请求格式错误"))
		return
	}
	b := &sqlBuilder{}
	set := []string{}
	if body.Title != nil {
		t := strings.TrimSpace(*body.Title)
		if t == "" || len([]rune(t)) > maxTitleLen {
			writeJSON(w, fail("标题长度不正确"))
			return
		}
		set = append(set, "title="+b.arg(t))
	}
	if body.Category != nil {
		if a.category(*body.Category) == nil {
			writeJSON(w, fail("版块不存在"))
			return
		}
		set = append(set, "category="+b.arg(*body.Category))
	}
	if body.Rank != nil {
		if *body.Rank != 255 && (*body.Rank < 0 || *body.Rank > 6) {
			writeJSON(w, fail("阅读权限错误"))
			return
		}
		set = append(set, "rank="+b.arg(*body.Rank))
	}
	if len(set) == 0 {
		writeJSON(w, fail("没有要修改的内容"))
		return
	}
	tag, err := a.db.Exec(ctx, `UPDATE posts SET `+strings.Join(set, ", ")+`, search_vec=NULL, updated_at=now() WHERE id=`+b.arg(id), b.args...)
	if err != nil || tag.RowsAffected() == 0 {
		writeJSON(w, fail("保存失败"))
		return
	}
	a.kickIndexer()
	js, _ := json.Marshal(body)
	a.audit(r, "edit_post", itoa(id), string(js))
	writeJSON(w, ok(nil))
}

func (a *App) adPostSummary(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	res, err := a.summarizePost(r.Context(), id)
	if err != nil {
		writeJSON(w, fail(errMessage(err, "AI 总结失败："+err.Error())))
		return
	}
	writeJSON(w, obj{"success": true, "data": res})
}

type bulkReq struct {
	IDs      []int64 `json:"ids"`
	Action   string  `json:"action"`
	Category string  `json:"category"`
}

func (a *App) adPostsBulk(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var req bulkReq
	if decodeJSON(r, &req) != nil || len(req.IDs) == 0 || len(req.IDs) > 200 {
		writeJSON(w, fail("请求格式错误"))
		return
	}
	simple := map[string]string{
		"pin": "pinned=true", "unpin": "pinned=false", "lock": "locked=true", "unlock": "locked=false",
		"award": "award=true", "unaward": "award=false", "rotate": "rotate=true", "unrotate": "rotate=false",
		"delete": "deleted=true", "restore": "deleted=false",
	}
	var n int64
	switch {
	case simple[req.Action] != "":
		tag, err := a.db.Exec(ctx, `UPDATE posts SET `+simple[req.Action]+` WHERE id = ANY($1)`, req.IDs)
		if err != nil {
			writeJSON(w, fail("操作失败"))
			return
		}
		n = tag.RowsAffected()
		if req.Action == "delete" {
			a.closePostReportCases(ctx, req.IDs, "在帖子管理中删除")
		}
	case req.Action == "move":
		if a.category(req.Category) == nil {
			writeJSON(w, fail("版块不存在"))
			return
		}
		tag, err := a.db.Exec(ctx, `UPDATE posts SET category=$2 WHERE id = ANY($1)`, req.IDs, req.Category)
		if err != nil {
			writeJSON(w, fail("操作失败"))
			return
		}
		n = tag.RowsAffected()
	case req.Action == "approve" || req.Action == "reject":
		var cids []int64
		rows, err := a.db.Query(ctx, `SELECT c.id FROM comments c WHERE c.post_id = ANY($1) AND c.floor=0`, req.IDs)
		if err == nil {
			for rows.Next() {
				var id int64
				if rows.Scan(&id) == nil {
					cids = append(cids, id)
				}
			}
			rows.Close()
		}
		n = int64(a.reviewComments(ctx, cids, req.Action == "approve"))
	default:
		writeJSON(w, fail("未知操作"))
		return
	}
	a.audit(r, "posts_"+req.Action, joinIDs(req.IDs), req.Category)
	writeJSON(w, obj{"success": true, "affected": n})
}

func joinIDs(ids []int64) string {
	s := make([]string, len(ids))
	for i, id := range ids {
		s[i] = itoa(id)
	}
	return strings.Join(s, ",")
}

// reviewComments approves or rejects pending comments (floor 0 = the post).
// Approved content is published and its notifications are sent.
func (a *App) reviewComments(ctx context.Context, ids []int64, approve bool) int {
	n := 0
	for _, id := range ids {
		var postID, authorID int64
		var floor int
		var html string
		var pending bool
		if a.db.QueryRow(ctx, `SELECT post_id, member_id, floor, html, pending FROM comments WHERE id=$1`, id).
			Scan(&postID, &authorID, &floor, &html, &pending) != nil || !pending {
			continue
		}
		err := a.withTx(ctx, func(tx pgx.Tx) error {
			if approve {
				if _, err := tx.Exec(ctx, `UPDATE comments SET pending=false WHERE id=$1`, id); err != nil {
					return err
				}
				if floor == 0 {
					_, err := tx.Exec(ctx, `UPDATE posts SET pending=false WHERE id=$1`, postID)
					return err
				}
				return nil
			}
			if _, err := tx.Exec(ctx, `UPDATE comments SET pending=false, deleted=true WHERE id=$1`, id); err != nil {
				return err
			}
			if floor == 0 {
				_, err := tx.Exec(ctx, `UPDATE posts SET pending=false, deleted=true WHERE id=$1`, postID)
				return err
			}
			return nil
		})
		if err != nil {
			continue
		}
		n++
		a.closeReportCases(ctx, []int64{id}, map[bool]string{true: "dismissed", false: "upheld"}[approve], "在审核队列中处理")
		// Content hidden after publication (AI flag, reports) already notified.
		var notified bool
		if approve {
			a.db.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM notifications WHERE comment_id=$1)`, id).Scan(&notified)
		}
		if approve && !notified {
			if author, _ := a.loadMember(ctx, authorID); author != nil {
				a.notify(ctx, author, &Post{ID: postID, MemberID: a.postAuthor(ctx, postID)}, id, floor, html, floor == 0)
			}
		}
	}
	return n
}

func (a *App) postAuthor(ctx context.Context, postID int64) int64 {
	var uid int64
	a.db.QueryRow(ctx, `SELECT member_id FROM posts WHERE id=$1`, postID).Scan(&uid)
	return uid
}

// ---- comments ----------------------------------------------------------------------

func (a *App) adComments(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	qs := r.URL.Query()
	page, size := pageArgs(r, 20, 100)
	b := &sqlBuilder{}
	kw := strings.TrimSpace(qs.Get("q"))
	if kw != "" {
		if tsq := searchQuery(kw); tsq != "" {
			b.add("c.search_vec @@ ?::tsquery", tsq)
		} else {
			b.add("false")
		}
	}
	if pid := queryInt(r, "post", 0); pid > 0 {
		b.add("c.post_id = ?", int64(pid))
	}
	if uid := a.memberRef(ctx, qs.Get("author")); uid != 0 {
		b.add("c.member_id = ?", uid)
	}
	if qs.Get("floor") != "all" {
		b.add("c.floor > 0")
	}
	order := " ORDER BY c.id DESC"
	switch qs.Get("status") {
	case "normal":
		b.add("NOT c.deleted AND NOT c.hidden AND NOT c.pending")
	case "pending":
		b.add("c.pending AND NOT c.deleted")
		order = " ORDER BY c.id ASC" // review queue: oldest first
	case "hidden":
		b.add("c.hidden AND NOT c.deleted")
	case "deleted":
		b.add("c.deleted")
	}
	if ip := strings.TrimSpace(qs.Get("ip")); ip != "" {
		b.add("c.ip = ?", ip)
	}
	where := b.sql()
	var total int
	a.db.QueryRow(ctx, `SELECT count(*) FROM comments c`+where, b.args...).Scan(&total)
	list, err := a.queryObjs(ctx, `SELECT c.id, c.post_id, p.title AS post_title, c.floor, c.member_id, m.name AS member_name, m.coin AS member_coin,
		m.created_at AS member_created, c.html, c.created_at, c.ip, c.hidden, c.deleted, c.pending, c.pinned, c.like_count, c.review_note
		FROM comments c JOIN posts p ON p.id=c.post_id JOIN members m ON m.id=c.member_id`+where+order+b.limit(page, size), b.args...)
	if err != nil {
		writeJSON(w, fail("查询失败："+err.Error()))
		return
	}
	for _, c := range list {
		c["excerpt"] = htmlExcerpt(fmt.Sprint(c["html"]), 300)
		delete(c, "html")
		if coin, ok := c["member_coin"].(int32); ok {
			c["member_level"] = levelFromCoin(int(coin))
		}
		delete(c, "member_coin")
	}
	listJSON(w, list, total, obj{"terms": highlightTerms(kw)})
}

func (a *App) adCommentsBulk(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var req bulkReq
	if decodeJSON(r, &req) != nil || len(req.IDs) == 0 || len(req.IDs) > 200 {
		writeJSON(w, fail("请求格式错误"))
		return
	}
	var n int64
	switch req.Action {
	case "approve", "reject":
		n = int64(a.reviewComments(ctx, req.IDs, req.Action == "approve"))
	case "hide", "unhide", "pin", "unpin":
		col := map[string]string{"hide": "hidden=true", "unhide": "hidden=false", "pin": "pinned=true", "unpin": "pinned=false"}[req.Action]
		tag, err := a.db.Exec(ctx, `UPDATE comments SET `+col+` WHERE id = ANY($1) AND floor>0`, req.IDs)
		if err != nil {
			writeJSON(w, fail("操作失败"))
			return
		}
		n = tag.RowsAffected()
	case "delete", "restore":
		del := req.Action == "delete"
		tag, err := a.db.Exec(ctx, `UPDATE comments SET deleted=$2, pending=CASE WHEN $2 THEN false ELSE pending END WHERE id = ANY($1) AND floor>0`, req.IDs, del)
		if err != nil {
			writeJSON(w, fail("操作失败"))
			return
		}
		n = tag.RowsAffected()
		// floor 0 stands for the whole post
		tag, _ = a.db.Exec(ctx, `UPDATE posts SET deleted=$2 WHERE id IN (SELECT post_id FROM comments WHERE id = ANY($1) AND floor=0)`, req.IDs, del)
		n += tag.RowsAffected()
		if del {
			a.closeReportCases(ctx, req.IDs, "upheld", "在评论管理中删除")
		}
	default:
		writeJSON(w, fail("未知操作"))
		return
	}
	a.audit(r, "comments_"+req.Action, joinIDs(req.IDs), "")
	writeJSON(w, obj{"success": true, "affected": n})
}

// ---- members ------------------------------------------------------------------------

func (a *App) adMembers(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	qs := r.URL.Query()
	page, size := pageArgs(r, 20, 100)
	b := &sqlBuilder{}
	if q := strings.TrimSpace(qs.Get("q")); q != "" {
		if id, err := strconv.ParseInt(q, 10, 64); err == nil {
			b.add("m.id = ?", id)
		} else if net.ParseIP(q) != nil {
			b.add("(m.register_ip = ? OR m.id IN (SELECT member_id FROM signin_history WHERE ip = ?))", q, q)
		} else {
			like := "%" + likeEscape(q) + "%"
			b.add("(m.name ILIKE ? OR m.email ILIKE ?)", like, like)
		}
	}
	switch qs.Get("filter") {
	case "admin":
		b.add("(m.is_admin OR m.id IN (SELECT member_id FROM member_roles mr JOIN roles r ON r.id=mr.role_id WHERE r.name IN ('admin','creater')))")
	case "suspended":
		b.add("m.suspended_until > now()")
	case "hidden":
		b.add("m.hide_all")
	case "new":
		b.add("m.created_at > now()-interval '7 days'")
	case "risky":
		b.add("m.id IN (SELECT member_id FROM risk_events WHERE created_at > now()-interval '7 days' AND member_id IS NOT NULL)")
	}
	order := " ORDER BY m.id DESC"
	switch qs.Get("sort") {
	case "old":
		order = " ORDER BY m.id ASC"
	case "coin":
		order = " ORDER BY m.coin DESC, m.id"
	case "posts":
		order = " ORDER BY m.n_post DESC, m.id"
	case "comments":
		order = " ORDER BY m.n_comment DESC, m.id"
	case "active":
		order = " ORDER BY m.last_active_at DESC NULLS LAST, m.id DESC"
	}
	where := b.sql()
	var total int
	a.db.QueryRow(ctx, `SELECT count(*) FROM members m`+where, b.args...).Scan(&total)
	list, err := a.queryObjs(ctx, `SELECT m.id, m.name, m.email, m.coin, m.stardust, m.n_post, m.n_comment, m.created_at, m.last_active_at,
		m.suspended_until, m.hide_all, m.register_ip, m.otp_enabled,
		COALESCE((SELECT string_agg(r.display_text, ',' ORDER BY r.id) FROM member_roles mr JOIN roles r ON r.id=mr.role_id WHERE mr.member_id=m.id), '') AS roles,
		(SELECT count(*) FROM risk_events e WHERE e.member_id=m.id AND e.created_at > now()-interval '7 days') AS risk7d
		FROM members m`+where+order+b.limit(page, size), b.args...)
	if err != nil {
		writeJSON(w, fail("查询失败："+err.Error()))
		return
	}
	for _, m := range list {
		if coin, ok := m["coin"].(int32); ok {
			m["level"] = levelFromCoin(int(coin))
		}
		if t, ok := m["suspended_until"].(time.Time); ok && t.Before(time.Now()) {
			m["suspended_until"] = nil
		}
	}
	listJSON(w, list, total, nil)
}

func (a *App) adMemberDetail(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id, _ := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	rows, err := a.queryObjs(ctx, `SELECT m.id, m.name, m.email, m.coin, m.stardust, m.bio, m.n_post, m.n_comment, m.n_fans, m.n_follows,
		m.created_at, m.last_active_at, m.suspended_until, m.hide_all, m.register_ip, m.otp_enabled, m.telegram_id, m.is_admin, m.invited_by,
		inv.name AS invited_by_name
		FROM members m LEFT JOIN members inv ON inv.id=m.invited_by WHERE m.id=$1`, id)
	if err != nil || len(rows) == 0 {
		writeJSON(w, fail("用户不存在"))
		return
	}
	m := rows[0]
	if coin, ok := m["coin"].(int32); ok {
		m["level"] = levelFromCoin(int(coin))
	}
	if t, ok := m["suspended_until"].(time.Time); ok && t.Before(time.Now()) {
		m["suspended_until"] = nil
	}
	roles, _ := a.queryObjs(ctx, `SELECT r.name, r.display_text FROM member_roles mr JOIN roles r ON r.id=mr.role_id WHERE mr.member_id=$1 ORDER BY r.id`, id)
	signins, _ := a.queryObjs(ctx, `SELECT ip, created_at FROM signin_history WHERE member_id=$1 ORDER BY id DESC LIMIT 20`, id)
	risk, _ := a.queryObjs(ctx, `SELECT id, kind, action, ip, target_type, target_id, detail, created_at FROM risk_events WHERE member_id=$1 ORDER BY id DESC LIMIT 20`, id)
	posts, _ := a.queryObjs(ctx, `SELECT id, title, created_at, deleted, pending, comment_count FROM posts WHERE member_id=$1 ORDER BY id DESC LIMIT 10`, id)
	comments, _ := a.queryObjs(ctx, `SELECT c.id, c.post_id, p.title AS post_title, c.floor, c.html, c.created_at, c.deleted, c.hidden, c.pending
		FROM comments c JOIN posts p ON p.id=c.post_id WHERE c.member_id=$1 AND c.floor>0 ORDER BY c.id DESC LIMIT 10`, id)
	for _, c := range comments {
		c["excerpt"] = htmlExcerpt(fmt.Sprint(c["html"]), 120)
		delete(c, "html")
	}
	// accounts that share a registration or sign-in address
	related, _ := a.queryObjs(ctx, `WITH ips AS (
			SELECT register_ip AS ip FROM members WHERE id=$1 AND register_ip IS NOT NULL
			UNION SELECT ip FROM signin_history WHERE member_id=$1
		)
		SELECT m.id, m.name, m.created_at, m.suspended_until,
			array_agg(DISTINCT x.ip) AS shared_ips
		FROM (
			SELECT id AS member_id, register_ip AS ip FROM members WHERE register_ip IN (SELECT ip FROM ips)
			UNION SELECT member_id, ip FROM signin_history WHERE ip IN (SELECT ip FROM ips)
		) x JOIN members m ON m.id=x.member_id WHERE m.id<>$1 GROUP BY m.id ORDER BY m.id DESC LIMIT 20`, id)
	var sessions int64
	sessions, _ = a.rdb.SCard(ctx, "usess:"+itoa(id)).Result()
	m["sessions"] = sessions
	writeJSON(w, obj{"success": true, "data": obj{"member": m, "roles": roles, "signins": signins, "risk": risk,
		"posts": posts, "comments": comments, "related": related}})
}

// adMemberAction handles account actions not covered by /api/admin/manage
// (coins, stardust, suspension and roles go through that endpoint so they
// appear in the public ruling log).
func (a *App) adMemberAction(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id, _ := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	var body struct {
		Action string `json:"action"`
	}
	if decodeJSON(r, &body) != nil {
		writeJSON(w, fail("请求格式错误"))
		return
	}
	target, _ := a.loadMember(ctx, id)
	if target == nil {
		writeJSON(w, fail("用户不存在"))
		return
	}
	if target.ID == currentUser(r).ID && (body.Action == "delete_content" || body.Action == "reset_otp") {
		writeJSON(w, fail("不能对自己的账号执行该操作"))
		return
	}
	if target.HasRole("creater") && !currentUser(r).HasRole("creater") {
		writeJSON(w, fail("不能操作站长账号"))
		return
	}
	switch body.Action {
	case "logout_all":
		toks, _ := a.rdb.SMembers(ctx, "usess:"+itoa(id)).Result()
		for _, t := range toks {
			a.rdb.Del(ctx, "sess:"+t)
		}
		a.rdb.Del(ctx, "usess:"+itoa(id))
	case "reset_otp":
		a.db.Exec(ctx, `UPDATE members SET otp_enabled=false, otp_secret=NULL WHERE id=$1`, id)
	case "unhide_content":
		a.db.Exec(ctx, `UPDATE members SET hide_all=false WHERE id=$1`, id)
	case "delete_content":
		// soft-delete everything the user posted (spam clean-up)
		a.db.Exec(ctx, `UPDATE comments SET deleted=true, pending=false WHERE member_id=$1 AND floor>0`, id)
		a.db.Exec(ctx, `UPDATE posts SET deleted=true, pending=false WHERE member_id=$1`, id)
	default:
		writeJSON(w, fail("未知操作"))
		return
	}
	a.audit(r, "member_"+body.Action, itoa(id), target.Name)
	writeJSON(w, ok(nil))
}

// ---- risk control -------------------------------------------------------------------

func (a *App) adRiskConfigGet(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, obj{"success": true, "data": a.riskConfig(r.Context()), "defaults": defaultRiskConfig()})
}

func (a *App) adRiskConfigSet(w http.ResponseWriter, r *http.Request) {
	var c RiskConfig
	if decodeJSON(r, &c) != nil {
		writeJSON(w, fail("请求格式错误"))
		return
	}
	for _, v := range []int{c.NewUserHours, c.NewUserWaitMinutes, c.NewUserPostsPerDay, c.NewUserCommentsHour, c.ReviewBelowLevel,
		c.LinkLevel, c.MaxLinks, c.PostIntervalSec, c.CommentIntervalSec, c.PostsPerDay, c.DuplicateMinutes, c.RegisterPerIPDay, c.LoginFailPerIP15m,
		c.ReportMinLevel, c.ReportPerDay, c.ReportHideThreshold} {
		if v < 0 || v > 100000 {
			writeJSON(w, fail("数值超出范围"))
			return
		}
	}
	if c.ReviewBelowLevel > 7 || c.LinkLevel > 7 || c.ReportMinLevel > 7 {
		writeJSON(w, fail("等级取值 0-7"))
		return
	}
	switch c.EmailDomainMode {
	case "off", "blacklist", "whitelist":
	default:
		writeJSON(w, fail("邮箱域名模式错误"))
		return
	}
	clean := []string{}
	for _, d := range c.EmailDomains {
		d = strings.ToLower(strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(d), "@")))
		if d != "" {
			clean = append(clean, d)
		}
	}
	c.EmailDomains = clean
	if err := a.saveSettingJSON(r.Context(), "risk", c); err != nil {
		writeJSON(w, fail("保存失败"))
		return
	}
	a.audit(r, "save_risk_config", "", "")
	writeJSON(w, ok(nil))
}

func (a *App) saveSettingJSON(ctx context.Context, key string, v any) error {
	js, err := json.Marshal(v)
	if err != nil {
		return err
	}
	_, err = a.db.Exec(ctx, `INSERT INTO site_settings (key, value, updated_at) VALUES ($1,$2,now())
		ON CONFLICT (key) DO UPDATE SET value=EXCLUDED.value, updated_at=now()`, key, string(js))
	a.invalidateSettings()
	return err
}

func (a *App) adWords(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	page, size := pageArgs(r, 50, 200)
	b := &sqlBuilder{}
	if q := strings.TrimSpace(r.URL.Query().Get("q")); q != "" {
		b.add("word ILIKE ?", "%"+likeEscape(q)+"%")
	}
	if act := r.URL.Query().Get("action"); act != "" {
		b.add("action = ?", act)
	}
	where := b.sql()
	var total int
	a.db.QueryRow(ctx, `SELECT count(*) FROM sensitive_words`+where, b.args...).Scan(&total)
	list, err := a.queryObjs(ctx, `SELECT id, word, action, replacement, hits, created_at FROM sensitive_words`+where+` ORDER BY id DESC`+b.limit(page, size), b.args...)
	if err != nil {
		writeJSON(w, fail("查询失败"))
		return
	}
	listJSON(w, list, total, nil)
}

func validWordAction(s string) bool { return s == "block" || s == "review" || s == "replace" }

func (a *App) adWordSave(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var body struct {
		ID          int64  `json:"id"`
		Word        string `json:"word"`
		Action      string `json:"action"`
		Replacement string `json:"replacement"`
	}
	if decodeJSON(r, &body) != nil {
		writeJSON(w, fail("请求格式错误"))
		return
	}
	body.Word = strings.TrimSpace(body.Word)
	if body.Word == "" || len([]rune(body.Word)) > 100 || !validWordAction(body.Action) {
		writeJSON(w, fail("参数错误"))
		return
	}
	if body.Replacement == "" {
		body.Replacement = "***"
	}
	var err error
	if body.ID > 0 {
		_, err = a.db.Exec(ctx, `UPDATE sensitive_words SET word=$2, action=$3, replacement=$4 WHERE id=$1`, body.ID, body.Word, body.Action, body.Replacement)
	} else {
		_, err = a.db.Exec(ctx, `INSERT INTO sensitive_words (word, action, replacement) VALUES ($1,$2,$3)`, body.Word, body.Action, body.Replacement)
	}
	if err != nil {
		writeJSON(w, fail("保存失败（可能已存在）"))
		return
	}
	a.invalidateRisk()
	a.audit(r, "save_word", body.Word, body.Action)
	writeJSON(w, ok(nil))
}

func (a *App) adWordsImport(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var body struct {
		Text        string `json:"text"`
		Action      string `json:"action"`
		Replacement string `json:"replacement"`
	}
	if decodeJSON(r, &body) != nil || !validWordAction(body.Action) {
		writeJSON(w, fail("请求格式错误"))
		return
	}
	if body.Replacement == "" {
		body.Replacement = "***"
	}
	added, skipped := 0, 0
	for _, line := range strings.FieldsFunc(body.Text, func(r rune) bool { return r == '\n' || r == ',' || r == '，' || r == '\r' }) {
		word := strings.TrimSpace(line)
		if word == "" || len([]rune(word)) > 100 {
			continue
		}
		tag, err := a.db.Exec(ctx, `INSERT INTO sensitive_words (word, action, replacement) VALUES ($1,$2,$3) ON CONFLICT DO NOTHING`, word, body.Action, body.Replacement)
		if err == nil && tag.RowsAffected() > 0 {
			added++
		} else {
			skipped++
		}
		if added+skipped >= 5000 {
			break
		}
	}
	a.invalidateRisk()
	a.audit(r, "import_words", "", fmt.Sprintf("added %d, skipped %d", added, skipped))
	writeJSON(w, obj{"success": true, "added": added, "skipped": skipped})
}

func (a *App) adWordDelete(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	a.db.Exec(r.Context(), `DELETE FROM sensitive_words WHERE id=$1`, id)
	a.invalidateRisk()
	a.audit(r, "delete_word", itoa(id), "")
	writeJSON(w, ok(nil))
}

func (a *App) adIPBans(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	page, size := pageArgs(r, 50, 200)
	b := &sqlBuilder{}
	if q := strings.TrimSpace(r.URL.Query().Get("q")); q != "" {
		if ip := net.ParseIP(q); ip != nil {
			b.add("cidr >>= ?::inet", q)
		} else {
			b.add("(cidr::text ILIKE ? OR reason ILIKE ?)", "%"+likeEscape(q)+"%", "%"+likeEscape(q)+"%")
		}
	}
	where := b.sql()
	var total int
	a.db.QueryRow(ctx, `SELECT count(*) FROM ip_bans`+where, b.args...).Scan(&total)
	list, err := a.queryObjs(ctx, `SELECT b.id, b.cidr::text AS cidr, b.scope, b.reason, b.expires_at, b.created_at, m.name AS created_by_name,
		(b.expires_at IS NOT NULL AND b.expires_at <= now()) AS expired
		FROM ip_bans b LEFT JOIN members m ON m.id=b.created_by`+where+` ORDER BY b.id DESC`+b.limit(page, size), b.args...)
	if err != nil {
		writeJSON(w, fail("查询失败"))
		return
	}
	listJSON(w, list, total, obj{"yourIP": clientIP(r)})
}

func (a *App) adIPBanSave(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var body struct {
		ID     int64  `json:"id"`
		CIDR   string `json:"cidr"`
		Scope  string `json:"scope"`
		Reason string `json:"reason"`
		Days   int    `json:"days"` // 0 = permanent
	}
	if decodeJSON(r, &body) != nil {
		writeJSON(w, fail("请求格式错误"))
		return
	}
	c := strings.TrimSpace(body.CIDR)
	if !strings.Contains(c, "/") {
		ip := net.ParseIP(c)
		if ip == nil {
			writeJSON(w, fail("IP 或 CIDR 格式错误"))
			return
		}
		if ip.To4() != nil {
			c += "/32"
		} else {
			c += "/128"
		}
	}
	_, ipnet, err := net.ParseCIDR(c)
	if err != nil {
		writeJSON(w, fail("IP 或 CIDR 格式错误"))
		return
	}
	if ones, bits := ipnet.Mask.Size(); bits-ones > 24 {
		writeJSON(w, fail("网段过大（IPv4 最大 /8，IPv6 最大 /104）"))
		return
	}
	if mine := net.ParseIP(clientIP(r)); mine != nil && ipnet.Contains(mine) {
		writeJSON(w, fail("不能封禁你当前使用的 IP"))
		return
	}
	if body.Scope != "all" {
		body.Scope = "write"
	}
	var expires any
	if body.Days > 0 {
		expires = time.Now().Add(time.Duration(body.Days) * 24 * time.Hour)
	}
	me := currentUser(r)
	if body.ID > 0 {
		_, err = a.db.Exec(ctx, `UPDATE ip_bans SET cidr=$2, scope=$3, reason=$4, expires_at=$5 WHERE id=$1`, body.ID, ipnet.String(), body.Scope, body.Reason, expires)
	} else {
		_, err = a.db.Exec(ctx, `INSERT INTO ip_bans (cidr, scope, reason, expires_at, created_by) VALUES ($1,$2,$3,$4,$5)`, ipnet.String(), body.Scope, body.Reason, expires, me.ID)
	}
	if err != nil {
		writeJSON(w, fail("保存失败"))
		return
	}
	a.invalidateRisk()
	a.audit(r, "save_ip_ban", ipnet.String(), body.Scope+" "+body.Reason)
	writeJSON(w, ok(nil))
}

func (a *App) adIPBanDelete(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	a.db.Exec(r.Context(), `DELETE FROM ip_bans WHERE id=$1`, id)
	a.invalidateRisk()
	a.audit(r, "delete_ip_ban", itoa(id), "")
	writeJSON(w, ok(nil))
}

func (a *App) adRiskEvents(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	qs := r.URL.Query()
	page, size := pageArgs(r, 30, 200)
	b := &sqlBuilder{}
	if k := qs.Get("kind"); k != "" {
		b.add("e.kind = ?", k)
	}
	if act := qs.Get("action"); act != "" {
		b.add("e.action = ?", act)
	}
	if uid := a.memberRef(ctx, qs.Get("member")); uid != 0 {
		b.add("e.member_id = ?", uid)
	}
	if ip := strings.TrimSpace(qs.Get("ip")); ip != "" {
		b.add("e.ip = ?", ip)
	}
	where := b.sql()
	var total int
	a.db.QueryRow(ctx, `SELECT count(*) FROM risk_events e`+where, b.args...).Scan(&total)
	list, err := a.queryObjs(ctx, `SELECT e.id, e.kind, e.action, e.member_id, m.name AS member_name, e.ip, e.target_type, e.target_id, e.detail, e.created_at
		FROM risk_events e LEFT JOIN members m ON m.id=e.member_id`+where+` ORDER BY e.id DESC`+b.limit(page, size), b.args...)
	if err != nil {
		writeJSON(w, fail("查询失败"))
		return
	}
	stats, _ := a.queryObjs(ctx, `SELECT kind, action, count(*) AS count FROM risk_events WHERE created_at > now()-interval '7 days' GROUP BY 1,2 ORDER BY 3 DESC`)
	listJSON(w, list, total, obj{"stats": stats})
}

// ---- AI --------------------------------------------------------------------------------

func maskKey(k string) string {
	if k == "" {
		return ""
	}
	if len(k) <= 8 {
		return "****"
	}
	return k[:4] + "…" + k[len(k)-4:]
}

func (a *App) adAIConfigGet(w http.ResponseWriter, r *http.Request) {
	c := a.aiConfig(r.Context())
	key := c.APIKey
	c.APIKey = ""
	var data obj
	js, _ := json.Marshal(c)
	json.Unmarshal(js, &data)
	delete(data, "api_key")
	writeJSON(w, obj{"success": true, "data": data, "keySet": key != "", "keyHint": maskKey(key),
		"envKey": os.Getenv("ANTHROPIC_API_KEY") != "", "defaultModel": defaultAIModel})
}

func (a *App) adAIConfigSet(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var c AIConfig
	if decodeJSON(r, &c) != nil {
		writeJSON(w, fail("请求格式错误"))
		return
	}
	old := a.aiConfig(ctx)
	switch {
	case c.APIKey == "":
		c.APIKey = old.APIKey // unchanged
	case c.APIKey == "__clear__":
		c.APIKey = ""
	}
	c.APIKey = strings.TrimSpace(c.APIKey)
	c.BaseURL = strings.TrimSpace(c.BaseURL)
	c.Model = strings.TrimSpace(c.Model)
	if c.Provider != "openai" {
		c.Provider = "anthropic"
	}
	if c.BaseURL != "" && !strings.HasPrefix(c.BaseURL, "https://") && !strings.HasPrefix(c.BaseURL, "http://") {
		writeJSON(w, fail("Base URL 必须以 http(s):// 开头"))
		return
	}
	if c.Model == "" {
		writeJSON(w, fail("请填写模型名称"))
		return
	}
	switch c.Effort {
	case "", "low", "medium", "high", "xhigh", "max":
	default:
		writeJSON(w, fail("effort 取值错误"))
		return
	}
	if c.TimeoutSec <= 0 || c.TimeoutSec > 600 {
		c.TimeoutSec = 60
	}
	if c.Moderation.Mode != "sync" {
		c.Moderation.Mode = "async"
	}
	switch c.Moderation.Scope {
	case "all", "new_users", "below_level":
	default:
		c.Moderation.Scope = "all"
	}
	if len(c.Moderation.Rules) > 4000 {
		writeJSON(w, fail("附加规则过长"))
		return
	}
	if err := a.saveSettingJSON(ctx, "ai", c); err != nil {
		writeJSON(w, fail("保存失败"))
		return
	}
	a.audit(r, "save_ai_config", c.Provider+" "+c.Model, fmt.Sprintf("enabled=%v moderation=%v/%s summary=%v report=%v/%v", c.Enabled, c.Moderation.Enabled, c.Moderation.Mode, c.Summary.Enabled, c.Report.Enabled, c.Report.AutoHide))
	writeJSON(w, ok(nil))
}

func (a *App) adAITest(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var body struct {
		Title   string `json:"title"`
		Content string `json:"content"`
	}
	if decodeJSON(r, &body) != nil || strings.TrimSpace(body.Content) == "" {
		writeJSON(w, fail("请输入测试内容"))
		return
	}
	cfg := a.aiConfig(ctx)
	if cfg.Provider == "anthropic" && cfg.APIKey == "" && os.Getenv("ANTHROPIC_API_KEY") == "" {
		writeJSON(w, fail("未配置 API Key"))
		return
	}
	start := time.Now()
	res, err := a.moderate(ctx, cfg, "test", "", 0, moderationInput{Kind: "帖子", Category: "测试", Title: body.Title, Content: body.Content, Level: 1, AgeDays: 1})
	if err != nil {
		writeJSON(w, fail("调用失败："+err.Error()))
		return
	}
	writeJSON(w, obj{"success": true, "data": res, "latency": time.Since(start).Milliseconds(), "model": cfg.Model, "provider": cfg.Provider})
}

func (a *App) adAILogs(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	qs := r.URL.Query()
	page, size := pageArgs(r, 30, 200)
	b := &sqlBuilder{}
	if f := qs.Get("feature"); f != "" {
		b.add("feature = ?", f)
	}
	if s := qs.Get("status"); s != "" {
		b.add("status = ?", s)
	}
	where := b.sql()
	var total int
	a.db.QueryRow(ctx, `SELECT count(*) FROM ai_logs`+where, b.args...).Scan(&total)
	list, err := a.queryObjs(ctx, `SELECT id, feature, provider, model, target_type, target_id, status, verdict, input_tokens, output_tokens, latency_ms, error, created_at
		FROM ai_logs`+where+` ORDER BY id DESC`+b.limit(page, size), b.args...)
	if err != nil {
		writeJSON(w, fail("查询失败"))
		return
	}
	stats, _ := a.queryObjs(ctx, `SELECT count(*) AS calls, count(*) FILTER (WHERE status<>'ok') AS errors,
		COALESCE(sum(input_tokens),0) AS input_tokens, COALESCE(sum(output_tokens),0) AS output_tokens,
		COALESCE(round(avg(latency_ms)),0) AS avg_latency,
		count(*) FILTER (WHERE verdict IN ('review','reject')) AS flagged
		FROM ai_logs WHERE created_at > now()-interval '24 hours'`)
	var st obj
	if len(stats) > 0 {
		st = stats[0]
	}
	listJSON(w, list, total, obj{"stats": st})
}

// ---- admin log ---------------------------------------------------------------------------

func (a *App) adAdminLogs(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	page, size := pageArgs(r, 30, 200)
	b := &sqlBuilder{}
	if uid := a.memberRef(ctx, r.URL.Query().Get("admin")); uid != 0 {
		b.add("l.admin_id = ?", uid)
	}
	if act := r.URL.Query().Get("action"); act != "" {
		b.add("l.action ILIKE ?", "%"+likeEscape(act)+"%")
	}
	where := b.sql()
	var total int
	a.db.QueryRow(ctx, `SELECT count(*) FROM admin_logs l`+where, b.args...).Scan(&total)
	list, err := a.queryObjs(ctx, `SELECT l.id, l.admin_id, m.name AS admin_name, l.action, l.target, l.detail, l.ip, l.created_at
		FROM admin_logs l LEFT JOIN members m ON m.id=l.admin_id`+where+` ORDER BY l.id DESC`+b.limit(page, size), b.args...)
	if err != nil {
		writeJSON(w, fail("查询失败"))
		return
	}
	listJSON(w, list, total, nil)
}
