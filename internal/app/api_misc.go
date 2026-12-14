package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
)

// ---- block list ---------------------------------------------------------

func (a *App) apiBlockList(w http.ResponseWriter, r *http.Request) {
	rows, err := a.db.Query(r.Context(), `SELECT b.blocked_id, m.name FROM block_list b JOIN members m ON m.id=b.blocked_id
		WHERE b.member_id=$1 ORDER BY b.created_at DESC`, currentUser(r).ID)
	if err != nil {
		writeJSON(w, fail("获取失败"))
		return
	}
	defer rows.Close()
	list := []obj{}
	for rows.Next() {
		var id int64
		var name string
		if rows.Scan(&id, &name) == nil {
			list = append(list, obj{"block_member_id": id, "block_member_name": name})
		}
	}
	writeJSON(w, obj{"success": true, "data": list})
}

func (a *App) apiBlockAdd(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	me := currentUser(r)
	var body struct {
		Name string `json:"block_member_name"`
	}
	if decodeJSON(r, &body) != nil {
		writeJSON(w, fail("请求格式错误"))
		return
	}
	m, _ := a.memberByName(ctx, strings.TrimSpace(body.Name))
	if m == nil {
		writeJSON(w, fail("用户不存在"))
		return
	}
	if m.ID == me.ID {
		writeJSON(w, fail("不能屏蔽自己"))
		return
	}
	var n int
	a.db.QueryRow(ctx, `SELECT count(*) FROM block_list WHERE member_id=$1`, me.ID).Scan(&n)
	if n >= 500 {
		writeJSON(w, fail("屏蔽列表已满"))
		return
	}
	a.db.Exec(ctx, `INSERT INTO block_list (member_id, blocked_id) VALUES ($1,$2) ON CONFLICT DO NOTHING`, me.ID, m.ID)
	writeJSON(w, ok(nil))
}

func (a *App) apiBlockDel(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ID flexInt `json:"block_member_id"`
	}
	if decodeJSON(r, &body) != nil || !body.ID.Valid {
		writeJSON(w, fail("请求格式错误"))
		return
	}
	a.db.Exec(r.Context(), `DELETE FROM block_list WHERE member_id=$1 AND blocked_id=$2`, currentUser(r).ID, body.ID.V)
	writeJSON(w, ok(nil))
}

// ---- preferences / style / homepage --------------------------------------

var prefDefaults = map[string]any{"enable_festivous_style": true}

func (a *App) apiPrefList(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Keys []string `json:"keys"`
	}
	if decodeJSON(r, &body) != nil {
		writeJSON(w, fail("请求格式错误"))
		return
	}
	data := obj{}
	for _, k := range body.Keys {
		if def, ok := prefDefaults[k]; ok {
			data[k] = def
		}
	}
	rows, err := a.db.Query(r.Context(), `SELECT key, value FROM preferences WHERE member_id=$1 AND key=ANY($2)`, currentUser(r).ID, body.Keys)
	if err == nil {
		for rows.Next() {
			var k string
			var v json.RawMessage
			if rows.Scan(&k, &v) == nil {
				if _, known := prefDefaults[k]; known {
					data[k] = v
				}
			}
		}
		rows.Close()
	}
	writeJSON(w, obj{"success": true, "data": data})
}

func (a *App) apiPrefSet(w http.ResponseWriter, r *http.Request) {
	var body map[string]json.RawMessage
	if decodeJSON(r, &body) != nil {
		writeJSON(w, fail("请求格式错误"))
		return
	}
	for k, v := range body {
		def, known := prefDefaults[k]
		if !known {
			writeJSON(w, fail("未知配置项"+k))
			return
		}
		if _, isBool := def.(bool); isBool && string(v) != "true" && string(v) != "false" {
			writeJSON(w, fail("配置值错误"))
			return
		}
		a.db.Exec(r.Context(), `INSERT INTO preferences (member_id, key, value) VALUES ($1,$2,$3)
			ON CONFLICT (member_id, key) DO UPDATE SET value=EXCLUDED.value`, currentUser(r).ID, k, []byte(v))
	}
	writeJSON(w, ok(nil))
}

// canCustomStyle: custom CSS is for Lv2 and up, developers and admins.
func canCustomStyle(m *Member) bool {
	return m != nil && (m.Rank() >= 2 || m.HasRole("dev") || m.Admin())
}

func (a *App) apiStyleGet(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, obj{"success": true, "data": currentUser(r).CustomStyle})
}

func (a *App) apiStyleSet(w http.ResponseWriter, r *http.Request) {
	me := currentUser(r)
	if !canCustomStyle(me) {
		writeJSON(w, fail("等级达到Lv2后才可以使用自定义样式"))
		return
	}
	var body struct {
		Style string `json:"style"`
	}
	if decodeJSON(r, &body) != nil {
		writeJSON(w, fail("请求格式错误"))
		return
	}
	if len(body.Style) > 64*1024 {
		writeJSON(w, fail("样式过长"))
		return
	}
	a.db.Exec(r.Context(), `UPDATE members SET custom_style=$2, style_updated=now() WHERE id=$1`, me.ID, body.Style)
	writeJSON(w, ok(nil))
}

func (a *App) apiHomepageGet(w http.ResponseWriter, r *http.Request) {
	rows, err := a.db.Query(r.Context(), `SELECT category, show_in_index FROM homepage_prefs WHERE member_id=$1`, currentUser(r).ID)
	if err != nil {
		writeJSON(w, fail("获取失败"))
		return
	}
	defer rows.Close()
	list := []obj{}
	for rows.Next() {
		var k string
		var v bool
		if rows.Scan(&k, &v) == nil {
			list = append(list, obj{"category": k, "showInIndex": v})
		}
	}
	writeJSON(w, obj{"success": true, "data": list})
}

func (a *App) apiHomepageSet(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Data []struct {
			Category    string `json:"category"`
			ShowInIndex bool   `json:"showInIndex"`
		} `json:"data"`
	}
	if decodeJSON(r, &body) != nil {
		writeJSON(w, fail("请求格式错误"))
		return
	}
	for _, d := range body.Data {
		c := a.category(d.Category)
		if c == nil || !c.Customizable {
			continue
		}
		a.db.Exec(r.Context(), `INSERT INTO homepage_prefs (member_id, category, show_in_index) VALUES ($1,$2,$3)
			ON CONFLICT (member_id, category) DO UPDATE SET show_in_index=EXCLUDED.show_in_index`, currentUser(r).ID, c.Key, d.ShowInIndex)
	}
	writeJSON(w, ok(nil))
}

// ---- stardust -----------------------------------------------------------

func (a *App) apiStardustList(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	last := func(k string) string {
		v := q[k]
		if len(v) == 0 {
			return ""
		}
		return v[len(v)-1]
	}
	where := []string{"true"}
	args := []any{}
	add := func(cond string, v any) {
		args = append(args, v)
		where = append(where, fmt.Sprintf(cond, len(args)))
	}
	for _, k := range []string{"id", "member_id", "peer_id", "comment_id", "ref_id"} {
		if s := last(k); s != "" {
			n, err := strconv.ParseInt(s, 10, 64)
			if err != nil {
				writeJSON(w, obj{"success": false, "message": "参数错误", "records": []any{}})
				return
			}
			add(k+"=$%d", n)
		}
	}
	if s := last("type"); s != "" {
		add("type=$%d", s)
	}
	if s := last("before_id"); s != "" {
		if n, err := strconv.ParseInt(s, 10, 64); err == nil {
			add("id<$%d", n)
		}
	}
	if s := last("after_id"); s != "" {
		if n, err := strconv.ParseInt(s, 10, 64); err == nil {
			add("id>$%d", n)
		}
	}
	parseTime := func(s string) (time.Time, bool) {
		if n, err := strconv.ParseInt(s, 10, 64); err == nil {
			return time.UnixMilli(n), true
		}
		if t, err := time.Parse(time.RFC3339, s); err == nil {
			return t, true
		}
		return time.Time{}, false
	}
	if t, okT := parseTime(last("before_time")); okT {
		add("created_at<$%d", t)
	}
	if t, okT := parseTime(last("after_time")); okT {
		add("created_at>$%d", t)
	}
	count := 1000
	if s := last("count"); s != "" {
		if n, err := strconv.Atoi(s); err == nil && n > 0 {
			count = n
		}
	}
	if count > 1000 {
		count = 1000
	}
	args = append(args, count+1)
	rows, err := a.db.Query(r.Context(), `SELECT id, member_id, peer_id, type, diff, result, ref_id, created_at, comment_id
		FROM stardust_logs WHERE `+strings.Join(where, " AND ")+fmt.Sprintf(` ORDER BY id DESC LIMIT $%d`, len(args)), args...)
	if err != nil {
		writeJSON(w, obj{"success": false, "message": "获取失败", "records": []any{}})
		return
	}
	defer rows.Close()
	list := []obj{}
	for rows.Next() {
		var id, mid, peer, ref int64
		var typ string
		var diff, result int
		var t time.Time
		var cid *int64
		if rows.Scan(&id, &mid, &peer, &typ, &diff, &result, &ref, &t, &cid) == nil {
			o := obj{"id": id, "member_id": mid, "peer_id": peer, "type": typ, "diff": diff, "result": result,
				"ref_id": ref, "created_at": isoTime(t)}
			if cid != nil {
				o["comment_id"] = *cid
			}
			list = append(list, o)
		}
	}
	more := len(list) > count
	if more {
		list = list[:count]
	}
	resp := obj{"success": true, "records": list, "exist_more": more}
	if len(list) > 0 {
		resp["cursor"] = list[len(list)-1]["id"]
	}
	writeJSON(w, resp)
}

func (a *App) originAllowed(r *http.Request, origin string) bool {
	origin = strings.TrimRight(origin, "/")
	if origin == "" {
		return false
	}
	if strings.EqualFold(origin, a.cfg.SiteURL) {
		return true
	}
	if u, err := url.Parse(origin); err == nil && u.Host == r.Host {
		return true
	}
	for _, o := range a.cfg.PaymentOrigins {
		if strings.EqualFold(o, origin) {
			return true
		}
	}
	return false
}

func (a *App) apiStardustPrepare(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ReceiverID flexInt `json:"receiver_id"`
		Origin     string  `json:"origin"`
	}
	if decodeJSON(r, &body) != nil || !body.ReceiverID.Valid {
		writeJSON(w, fail("收款人错误"))
		return
	}
	var name string
	if a.db.QueryRow(r.Context(), `SELECT name FROM members WHERE id=$1`, body.ReceiverID.V).Scan(&name) != nil {
		writeJSON(w, fail("收款人不存在"))
		return
	}
	writeJSON(w, obj{"success": true, "receiver_name": name, "allowedOrigin": a.originAllowed(r, body.Origin)})
}

func (a *App) apiStardustSend(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	me := currentUser(r)
	var body struct {
		MemberID flexInt `json:"member_id"`
		Diff     flexInt `json:"diff"`
		RefID    flexInt `json:"ref_id"`
		Onetime  bool    `json:"onetime"`
	}
	if decodeJSON(r, &body) != nil {
		writeJSON(w, fail("请求格式错误"))
		return
	}
	switch {
	case !body.MemberID.Valid || body.MemberID.V <= 0:
		writeJSON(w, fail("收款人UID错误"))
		return
	case !body.Diff.Valid || body.Diff.V <= 0 || body.Diff.V > 1_000_000:
		writeJSON(w, fail("数额必须为正整数"))
		return
	case !body.RefID.Valid || body.RefID.V <= 0:
		writeJSON(w, fail("Ref ID必须为正整数"))
		return
	case body.MemberID.V == me.ID:
		writeJSON(w, fail("不能给自己转账"))
		return
	}
	to, diff, ref := body.MemberID.V, int(body.Diff.V), body.RefID.V
	err := a.withTx(ctx, func(tx pgx.Tx) error {
		var exists bool
		if tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM members WHERE id=$1)`, to).Scan(&exists); !exists {
			return uerr("收款人不存在")
		}
		// serialize transfers of one payer
		tx.Exec(ctx, `SELECT 1 FROM members WHERE id=$1 FOR UPDATE`, me.ID)
		if body.Onetime {
			var paid bool
			tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM stardust_logs WHERE member_id=$1 AND peer_id=$2 AND ref_id=$3 AND type='transfer' AND diff>0)`,
				to, me.ID, ref).Scan(&paid)
			if paid {
				return uerr("你已经付过款了")
			}
		}
		if _, err := addStardust(ctx, tx, me.ID, to, "transfer", -diff, ref, nil); err != nil {
			return err
		}
		_, err := addStardust(ctx, tx, to, me.ID, "transfer", diff, ref, nil)
		return err
	})
	if err != nil {
		writeJSON(w, fail(errMessage(err, "发送失败")))
		return
	}
	writeJSON(w, ok(nil))
}

// ---- votes --------------------------------------------------------------

func (a *App) apiVoteCreate(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	me := currentUser(r)
	var body struct {
		Title    string   `json:"title"`
		Multiple bool     `json:"multiple"`
		IsPublic bool     `json:"isPublic"`
		Items    []string `json:"items"`
	}
	if decodeJSON(r, &body) != nil {
		writeJSON(w, fail("请求格式错误"))
		return
	}
	title := strings.TrimSpace(body.Title)
	if title == "" || utf8.RuneCountInString(title) > 200 {
		writeJSON(w, fail("标题不可以为空白"))
		return
	}
	if len(body.Items) == 0 || len(body.Items) > 50 {
		writeJSON(w, fail("选项数量错误"))
		return
	}
	for _, it := range body.Items {
		if strings.TrimSpace(it) == "" || utf8.RuneCountInString(it) > 200 {
			writeJSON(w, fail("不可以有空白选项"))
			return
		}
	}
	if !a.rateLimit(ctx, "vote:"+itoa(me.ID), 10, time.Hour) {
		writeJSON(w, fail("创建投票过于频繁"))
		return
	}
	var id int64
	err := a.withTx(ctx, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `INSERT INTO votes (member_id, title, multiple, is_public) VALUES ($1,$2,$3,$4) RETURNING id`,
			me.ID, title, body.Multiple, body.IsPublic).Scan(&id); err != nil {
			return err
		}
		for i, it := range body.Items {
			if _, err := tx.Exec(ctx, `INSERT INTO vote_items (vote_id, text, sort) VALUES ($1,$2,$3)`, id, strings.TrimSpace(it), i); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		writeJSON(w, fail("创建投票失败"))
		return
	}
	writeJSON(w, obj{"success": true, "vote": obj{"id": id}})
}

func (a *App) voters(ctx context.Context, itemID int64, page int) []int64 {
	out := []int64{}
	rows, err := a.db.Query(ctx, `SELECT member_id FROM vote_records WHERE item_id=$1 ORDER BY created_at, member_id LIMIT 10 OFFSET $2`, itemID, (page-1)*10)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		if rows.Scan(&id) == nil {
			out = append(out, id)
		}
	}
	return out
}

func (a *App) apiVoteGet(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	me := currentUser(r)
	id, _ := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	var uid int64
	var title string
	var multiple, public, locked, deleted bool
	if a.db.QueryRow(ctx, `SELECT member_id, title, multiple, is_public, locked, deleted FROM votes WHERE id=$1`, id).
		Scan(&uid, &title, &multiple, &public, &locked, &deleted) != nil || deleted {
		writeJSON(w, fail("投票不存在或已被删除"))
		return
	}
	rows, err := a.db.Query(ctx, `SELECT i.id, i.text, (SELECT count(*) FROM vote_records v WHERE v.item_id=i.id) FROM vote_items i WHERE i.vote_id=$1 ORDER BY i.sort`, id)
	if err != nil {
		writeJSON(w, fail("获取投票统计失败"))
		return
	}
	type item struct {
		id    int64
		text  string
		count int
	}
	var items []item
	for rows.Next() {
		var it item
		if rows.Scan(&it.id, &it.text, &it.count) == nil {
			items = append(items, it)
		}
	}
	rows.Close()
	mine := map[int64]bool{}
	if me != nil {
		rs, err := a.db.Query(ctx, `SELECT item_id FROM vote_records WHERE vote_id=$1 AND member_id=$2`, id, me.ID)
		if err == nil {
			for rs.Next() {
				var iid int64
				if rs.Scan(&iid) == nil {
					mine[iid] = true
				}
			}
			rs.Close()
		}
	}
	list := []obj{}
	for _, it := range items {
		o := obj{"vote_item_id": it.id, "text": it.text, "count": it.count, "voted": mine[it.id], "voters": []int64{}}
		if public {
			o["voters"] = a.voters(ctx, it.id, 1)
		}
		list = append(list, o)
	}
	writeJSON(w, obj{"success": true, "vote": obj{"id": id, "title": title, "uid": uid, "isPublic": public,
		"locked": locked, "multiple": multiple, "items": list}})
}

func (a *App) apiVoteFor(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	me := currentUser(r)
	var body struct {
		IDs []flexInt `json:"ids"`
	}
	if decodeJSON(r, &body) != nil || len(body.IDs) == 0 {
		writeJSON(w, fail("未作出投票"))
		return
	}
	ids := []int64{}
	seen := map[int64]bool{}
	for _, f := range body.IDs {
		if f.Valid && !seen[f.V] {
			seen[f.V] = true
			ids = append(ids, f.V)
		}
	}
	err := a.withTx(ctx, func(tx pgx.Tx) error {
		var voteIDs []int64
		rows, err := tx.Query(ctx, `SELECT DISTINCT vote_id FROM vote_items WHERE id=ANY($1)`, ids)
		if err != nil {
			return err
		}
		for rows.Next() {
			var v int64
			rows.Scan(&v)
			voteIDs = append(voteIDs, v)
		}
		rows.Close()
		var cnt int
		tx.QueryRow(ctx, `SELECT count(*) FROM vote_items WHERE id=ANY($1)`, ids).Scan(&cnt)
		if len(voteIDs) != 1 || cnt != len(ids) {
			return uerr("投票选项错误")
		}
		vid := voteIDs[0]
		var multiple, locked, deleted bool
		if err := tx.QueryRow(ctx, `SELECT multiple, locked, deleted FROM votes WHERE id=$1 FOR UPDATE`, vid).Scan(&multiple, &locked, &deleted); err != nil || deleted {
			return uerr("投票不存在")
		}
		if locked {
			return uerr("投票已锁定")
		}
		if !multiple && len(ids) != 1 {
			return uerr("单选投票只能选择一项")
		}
		var voted bool
		tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM vote_records WHERE vote_id=$1 AND member_id=$2)`, vid, me.ID).Scan(&voted)
		if voted {
			return uerr("你已经投过票了")
		}
		for _, iid := range ids {
			if _, err := tx.Exec(ctx, `INSERT INTO vote_records (vote_id, item_id, member_id) VALUES ($1,$2,$3)`, vid, iid, me.ID); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		writeJSON(w, fail(errMessage(err, "提交投票失败")))
		return
	}
	writeJSON(w, ok(nil))
}

func (a *App) apiVoteLock(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	me := currentUser(r)
	id, _ := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	var body struct {
		Locked bool `json:"locked"`
	}
	if decodeJSON(r, &body) != nil {
		writeJSON(w, fail("请求格式错误"))
		return
	}
	var owner int64
	var locked bool
	if a.db.QueryRow(ctx, `SELECT member_id, locked FROM votes WHERE id=$1 AND NOT deleted`, id).Scan(&owner, &locked) != nil {
		writeJSON(w, fail("投票不存在"))
		return
	}
	if owner != me.ID && !me.Admin() {
		writeJSON(w, fail("没有权限"))
		return
	}
	if !body.Locked && locked && !me.Admin() {
		writeJSON(w, fail("该投票已被锁定"))
		return
	}
	a.db.Exec(ctx, `UPDATE votes SET locked=$2 WHERE id=$1`, id, body.Locked)
	writeJSON(w, ok(nil))
}

func (a *App) apiVoteDelete(w http.ResponseWriter, r *http.Request) {
	if !currentUser(r).Admin() {
		writeJSON(w, fail("没有权限"))
		return
	}
	id, _ := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	a.db.Exec(r.Context(), `UPDATE votes SET deleted=true WHERE id=$1`, id)
	writeJSON(w, ok(nil))
}

func (a *App) apiVoterOfItem(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id := int64(queryInt(r, "id", 0))
	page := queryInt(r, "page", 1)
	if page < 1 {
		page = 1
	}
	var public, deleted bool
	if a.db.QueryRow(ctx, `SELECT v.is_public, v.deleted FROM vote_items i JOIN votes v ON v.id=i.vote_id WHERE i.id=$1`, id).Scan(&public, &deleted) != nil || deleted {
		writeJSON(w, fail("投票不存在"))
		return
	}
	if !public {
		writeJSON(w, fail("匿名投票不公开投票人"))
		return
	}
	writeJSON(w, obj{"success": true, "voters": a.voters(ctx, id, page)})
}

// ---- promotions ---------------------------------------------------------

func (a *App) apiPromotionList(w http.ResponseWriter, r *http.Request) {
	rows, err := a.db.Query(r.Context(), `SELECT target, img, title, sort FROM promotions WHERE enabled ORDER BY sort, id`)
	if err != nil {
		writeJSON(w, fail("获取失败"))
		return
	}
	defer rows.Close()
	list := []obj{}
	for rows.Next() {
		var t, img, title string
		var order int
		if rows.Scan(&t, &img, &title, &order) == nil {
			list = append(list, obj{"target": t, "img": img, "title": title, "order": order})
		}
	}
	writeJSON(w, obj{"success": true, "data": list})
}

// ---- ruling (moderation log) ---------------------------------------------

const rulingSelect = `SELECT r.id, r.request, r.admin_member_id, am.name, r.target_member_id, tm.name, r.post_id, r.comment_id,
	r.floor_index, r.created_at FROM rulings r JOIN members am ON am.id=r.admin_member_id JOIN members tm ON tm.id=r.target_member_id `

func (a *App) queryRulings(ctx context.Context, sql string, args ...any) ([]obj, error) {
	rows, err := a.db.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []obj{}
	for rows.Next() {
		var id, aid, tid, pid, cid int64
		var req, aname, tname string
		var floor int
		var t time.Time
		if rows.Scan(&id, &req, &aid, &aname, &tid, &tname, &pid, &cid, &floor, &t) == nil {
			list = append(list, obj{"id": id, "request": req, "admin_member_id": aid, "admin_member_name": aname,
				"target_member_id": tid, "target_member_name": tname, "post_id": pid, "comment_id": cid,
				"floor_index": floor, "created_at": isoTime(t)})
		}
	}
	return list, rows.Err()
}

func (a *App) apiRulingPage(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	page, err := strconv.Atoi(chi.URLParam(r, "page"))
	if err != nil || page < 1 {
		page = 1
	}
	if page > 100 {
		page = 100
	}
	where, args := "", []any{}
	if s := strings.TrimSpace(r.URL.Query().Get("search")); s != "" {
		args = append(args, s)
		where = ` WHERE lower(tm.name)=lower($1)`
	}
	var total int
	a.db.QueryRow(ctx, `SELECT count(*) FROM rulings r JOIN members tm ON tm.id=r.target_member_id`+where, args...).Scan(&total)
	args = append(args, (page-1)*20)
	list, err := a.queryRulings(ctx, rulingSelect+where+fmt.Sprintf(` ORDER BY r.id DESC LIMIT 20 OFFSET $%d`, len(args)), args...)
	if err != nil {
		writeJSON(w, fail("获取失败"))
		return
	}
	writeJSON(w, obj{"success": true, "total": total, "data": list})
}

func (a *App) apiRulingID(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	list, err := a.queryRulings(r.Context(), rulingSelect+` WHERE r.id=$1`, id)
	if err != nil {
		writeJSON(w, fail("获取失败"))
		return
	}
	writeJSON(w, obj{"success": true, "total": len(list), "data": list})
}

// ---- admin moderation (used by /static/js/admin-panel.js) ------------------

type manageReq struct {
	Target struct {
		ID  *int64 `json:"id,omitempty"`
		UID *int64 `json:"uid,omitempty"`
	} `json:"target"`
	Coin *struct {
		CoinDiff int    `json:"coin_diff"`
		Reason   string `json:"reason"`
	} `json:"coin,omitempty"`
	Stardust *struct {
		StardustDiff int `json:"stardust_diff"`
	} `json:"stardust,omitempty"`
	PostSummary *struct {
		Title    *string `json:"title,omitempty"`
		Category *string `json:"category,omitempty"`
		Rank     *int    `json:"rank,omitempty"`
		Locked   *bool   `json:"locked,omitempty"`
		Award    *bool   `json:"award,omitempty"`
		Pinned   *bool   `json:"pinned,omitempty"`
		Rotate   *bool   `json:"rotate,omitempty"`
	} `json:"postSummary,omitempty"`
	HideComment *struct {
		Status bool `json:"status"`
	} `json:"hideComment,omitempty"`
	PinComment *struct {
		Status bool `json:"status"`
	} `json:"pinComment,omitempty"`
	DeleteComment *struct {
		Status bool `json:"status"`
	} `json:"deleteComment,omitempty"`
	Suspend *struct {
		Status bool `json:"status"`
		Value  int  `json:"value"`
	} `json:"suspend,omitempty"`
	Role *struct {
		Name   string `json:"name"`
		Status bool   `json:"status"`
	} `json:"role,omitempty"`
}

// apiAdminTarget returns the current state of a comment/post/user for the panel.
func (a *App) apiAdminTarget(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	cid := int64(queryInt(r, "commentId", -1))
	uid := int64(queryInt(r, "uid", 0))
	out := obj{"success": true}
	if cid > 0 {
		var pid int64
		var floor int
		var hidden, pinned, deleted bool
		if a.db.QueryRow(ctx, `SELECT post_id, floor, hidden, pinned, deleted, member_id FROM comments WHERE id=$1`, cid).
			Scan(&pid, &floor, &hidden, &pinned, &deleted, &uid) != nil {
			writeJSON(w, fail("评论不存在"))
			return
		}
		out["comment"] = obj{"id": cid, "floor": floor, "hidden": hidden, "pinned": pinned, "deleted": deleted, "post_id": pid}
		if p, _ := a.loadPost(ctx, nil, pid, false); p != nil {
			out["post"] = obj{"id": p.ID, "title": p.Title, "category": p.Category, "rank": p.Rank, "locked": p.Locked,
				"award": p.Award, "pinned": p.Pinned, "rotate": p.Rotate, "deleted": p.Deleted}
		}
	}
	if m, _ := a.loadMember(ctx, uid); m != nil {
		var until any
		if m.Suspended() {
			until = isoTime(*m.SuspendedUntil)
		}
		out["member"] = obj{"id": m.ID, "name": m.Name, "coin": m.Coin, "stardust": m.Stardust, "hide_all": m.HideAll,
			"suspended_until": until, "roles": rolesOrEmpty(m.Roles)}
	}
	cats := []obj{}
	for _, c := range a.categories() {
		cats = append(cats, obj{"key": c.Key, "cn_text": c.CnText})
	}
	out["categories"] = cats
	roles := []obj{}
	rows, err := a.db.Query(ctx, `SELECT name, display_text FROM roles ORDER BY id`)
	if err == nil {
		for rows.Next() {
			var n, d string
			if rows.Scan(&n, &d) == nil {
				roles = append(roles, obj{"name": n, "display_text": d})
			}
		}
		rows.Close()
	}
	out["roles"] = roles
	writeJSON(w, out)
}

func (a *App) apiAdminManage(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	me := currentUser(r)
	var req manageReq
	if decodeJSON(r, &req) != nil {
		writeJSON(w, fail("请求格式错误"))
		return
	}
	var targetUID, postID, commentID int64 = 0, -1, -1
	floor := -1
	var post *Post
	if req.Target.ID != nil {
		commentID = *req.Target.ID
		if a.db.QueryRow(ctx, `SELECT member_id, post_id, floor FROM comments WHERE id=$1`, commentID).Scan(&targetUID, &postID, &floor) != nil {
			writeJSON(w, fail("评论不存在"))
			return
		}
		post, _ = a.loadPost(ctx, nil, postID, false)
		req.Target.UID = nil
	} else if req.Target.UID != nil {
		targetUID = *req.Target.UID
		var exists bool
		if a.db.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM members WHERE id=$1)`, targetUID).Scan(&exists); !exists {
			writeJSON(w, fail("用户不存在"))
			return
		}
	} else {
		writeJSON(w, fail("缺少操作对象"))
		return
	}
	if req.PostSummary != nil && (post == nil || floor != 0) {
		req.PostSummary = nil
	}
	if req.PostSummary != nil && req.PostSummary.Category != nil && a.category(*req.PostSummary.Category) == nil {
		writeJSON(w, fail("版块不存在"))
		return
	}
	if req.PinComment != nil && commentID < 0 {
		req.PinComment = nil
	}
	if req.DeleteComment != nil && commentID < 0 {
		req.DeleteComment = nil
	}
	err := a.withTx(ctx, func(tx pgx.Tx) error {
		if c := req.Coin; c != nil && c.CoinDiff != 0 {
			reason := strings.TrimSpace(c.Reason)
			if reason == "" {
				reason = "管理员调整"
			}
			if _, err := addCoin(ctx, tx, targetUID, c.CoinDiff, reason, false); err != nil {
				return err
			}
		}
		if s := req.Stardust; s != nil && s.StardustDiff != 0 {
			if _, err := addStardust(ctx, tx, targetUID, 0, "admin", s.StardustDiff, 10, nil); err != nil {
				return err
			}
		}
		if ps := req.PostSummary; ps != nil {
			set := func(col string, v any) error {
				_, err := tx.Exec(ctx, `UPDATE posts SET `+col+`=$2 WHERE id=$1`, postID, v)
				return err
			}
			if ps.Title != nil && strings.TrimSpace(*ps.Title) != "" {
				set("title", strings.TrimSpace(*ps.Title))
			}
			if ps.Category != nil {
				set("category", *ps.Category)
			}
			if ps.Rank != nil {
				set("rank", *ps.Rank)
			}
			if ps.Locked != nil {
				set("locked", *ps.Locked)
			}
			if ps.Award != nil {
				set("award", *ps.Award)
			}
			if ps.Pinned != nil {
				set("pinned", *ps.Pinned)
			}
			if ps.Rotate != nil {
				set("rotate", *ps.Rotate)
			}
		}
		if h := req.HideComment; h != nil {
			if commentID > 0 {
				tx.Exec(ctx, `UPDATE comments SET hidden=$2 WHERE id=$1`, commentID, h.Status)
			} else {
				tx.Exec(ctx, `UPDATE members SET hide_all=$2 WHERE id=$1`, targetUID, h.Status)
			}
		}
		if p := req.PinComment; p != nil {
			tx.Exec(ctx, `UPDATE comments SET pinned=$2 WHERE id=$1`, commentID, p.Status)
		}
		if d := req.DeleteComment; d != nil {
			if floor == 0 {
				tx.Exec(ctx, `UPDATE posts SET deleted=$2 WHERE id=$1`, postID, d.Status)
			} else {
				tx.Exec(ctx, `UPDATE comments SET deleted=$2 WHERE id=$1`, commentID, d.Status)
			}
		}
		if s := req.Suspend; s != nil {
			if s.Status && s.Value > 0 {
				tx.Exec(ctx, `UPDATE members SET suspended_until=now()+make_interval(days => $2) WHERE id=$1`, targetUID, s.Value)
			} else {
				tx.Exec(ctx, `UPDATE members SET suspended_until=NULL WHERE id=$1`, targetUID)
			}
		}
		if rl := req.Role; rl != nil {
			if !me.HasRole("creater") {
				return uerr("只有站长可以修改角色")
			}
			if rl.Status {
				tx.Exec(ctx, `INSERT INTO member_roles (member_id, role_id) SELECT $1, id FROM roles WHERE name=$2 ON CONFLICT DO NOTHING`, targetUID, rl.Name)
			} else {
				tx.Exec(ctx, `DELETE FROM member_roles WHERE member_id=$1 AND role_id=(SELECT id FROM roles WHERE name=$2)`, targetUID, rl.Name)
			}
			if rl.Name == "admin" {
				tx.Exec(ctx, `UPDATE members SET is_admin=$2 WHERE id=$1`, targetUID, rl.Status)
			}
		}
		reqJSON, _ := json.Marshal(req)
		_, err := tx.Exec(ctx, `INSERT INTO rulings (request, admin_member_id, target_member_id, post_id, comment_id, floor_index)
			VALUES ($1,$2,$3,$4,$5,$6)`, string(reqJSON), me.ID, targetUID, postID, commentID, floor)
		return err
	})
	if err != nil {
		var ue userErr
		if errors.As(err, &ue) {
			writeJSON(w, fail(ue.msg))
			return
		}
		writeJSON(w, fail("操作失败"))
		return
	}
	writeJSON(w, ok(nil))
}
