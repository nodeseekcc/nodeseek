package app

import (
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"
)

func (a *App) apiUnreadCount(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, obj{"success": true, "unreadCount": a.unreadCount(r.Context(), currentUser(r).ID)})
}

func (a *App) apiNotifyList(kind string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		me := currentUser(r)
		rows, err := a.db.Query(r.Context(), `SELECT n.id, n.viewed, n.comment_id, n.floor_id, n.created_at, n.commenter_id,
			m.name, p.title, n.post_id, COALESCE((SELECT id FROM comments WHERE post_id=n.post_id AND floor=0),0)
			FROM notifications n JOIN members m ON m.id=n.commenter_id JOIN posts p ON p.id=n.post_id
			WHERE n.member_id=$1 AND n.kind=$2 AND NOT p.deleted ORDER BY n.id DESC LIMIT 50`, me.ID, kind)
		if err != nil {
			writeJSON(w, fail("获取失败"))
			return
		}
		defer rows.Close()
		list := []obj{}
		for rows.Next() {
			var id, cid, commenter, pid, first int64
			var viewed bool
			var floor int
			var t time.Time
			var name, title string
			if rows.Scan(&id, &viewed, &cid, &floor, &t, &commenter, &name, &title, &pid, &first) == nil {
				list = append(list, obj{"id": id, "viewed": boolInt(viewed), "comment_id": cid, "floor_id": floor,
					"created_at": isoTime(t), "commenter_id": commenter, "commenter_name": name, "title": title,
					"post_id": pid, "first_comment_id": first})
			}
		}
		writeJSON(w, obj{"success": true, "data": list})
	}
}

func idList(v any) []int64 {
	arr, _ := v.([]any)
	var out []int64
	for _, x := range arr {
		var s string
		switch t := x.(type) {
		case string:
			s = t
		default:
			s = strings.TrimSpace(toString(t))
		}
		if n, err := strconv.ParseInt(s, 10, 64); err == nil {
			out = append(out, n)
		}
		if len(out) >= 1000 {
			break
		}
	}
	return out
}

func toString(v any) string {
	switch t := v.(type) {
	case interface{ String() string }:
		return t.String()
	case float64:
		return strconv.FormatFloat(t, 'f', -1, 64)
	}
	return ""
}

func (a *App) apiNotifyMark(kind, field string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		me := currentUser(r)
		if r.URL.Query().Get("all") == "true" {
			a.db.Exec(ctx, `UPDATE notifications SET viewed=true WHERE member_id=$1 AND kind=$2 AND NOT viewed`, me.ID, kind)
			writeJSON(w, ok(nil))
			return
		}
		var body map[string]any
		if decodeJSON(r, &body) != nil {
			writeJSON(w, fail("请求格式错误"))
			return
		}
		ids := idList(body[field])
		if len(ids) > 0 {
			a.db.Exec(ctx, `UPDATE notifications SET viewed=true WHERE member_id=$1 AND kind=$2 AND id=ANY($3)`, me.ID, kind, ids)
		}
		writeJSON(w, ok(nil))
	}
}

func (a *App) apiMarkViewedComments(w http.ResponseWriter, r *http.Request) {
	var body map[string]any
	if decodeJSON(r, &body) != nil {
		writeJSON(w, fail("请求格式错误"))
		return
	}
	ids := idList(body["comments"])
	if len(ids) > 0 {
		a.db.Exec(r.Context(), `UPDATE notifications SET viewed=true WHERE member_id=$1 AND kind='reply' AND comment_id=ANY($2) AND NOT viewed`,
			currentUser(r).ID, ids)
	}
	writeJSON(w, ok(nil))
}

func (a *App) apiMessageList(w http.ResponseWriter, r *http.Request) {
	me := currentUser(r)
	rows, err := a.db.Query(r.Context(), `SELECT x.id, x.sender_id, x.receiver_id, x.content, x.created_at, x.viewed, s.name, rc.name FROM (
			SELECT DISTINCT ON (LEAST(sender_id, receiver_id), GREATEST(sender_id, receiver_id)) *
			FROM messages WHERE sender_id=$1 OR receiver_id=$1
			ORDER BY LEAST(sender_id, receiver_id), GREATEST(sender_id, receiver_id), id DESC) x
		JOIN members s ON s.id=x.sender_id JOIN members rc ON rc.id=x.receiver_id
		ORDER BY x.id DESC LIMIT 100`, me.ID)
	if err != nil {
		writeJSON(w, fail("获取“消息列表”失败"))
		return
	}
	defer rows.Close()
	list := []obj{}
	for rows.Next() {
		var id, sid, rid int64
		var content, sname, rname string
		var t time.Time
		var viewed bool
		if rows.Scan(&id, &sid, &rid, &content, &t, &viewed, &sname, &rname) == nil {
			list = append(list, obj{"receiver_id": rid, "sender_id": sid, "max_id": id, "content": content,
				"created_at": isoTime(t), "viewed": boolInt(viewed), "sender_name": sname, "receiver_name": rname})
		}
	}
	writeJSON(w, obj{"success": true, "msgArray": list})
}

func (a *App) apiMessageWith(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	me := currentUser(r)
	uid, err := strconv.ParseInt(chi.URLParam(r, "uid"), 10, 64)
	if err != nil {
		writeJSON(w, fail("用户不存在"))
		return
	}
	peer, err := a.loadMember(ctx, uid)
	if err != nil || peer == nil {
		writeJSON(w, fail("用户不存在"))
		return
	}
	rows, err := a.db.Query(ctx, `SELECT id, sender_id, receiver_id, content, created_at, viewed, is_markdown FROM messages
		WHERE (sender_id=$1 AND receiver_id=$2) OR (sender_id=$2 AND receiver_id=$1) ORDER BY id DESC LIMIT 200`, me.ID, uid)
	if err != nil {
		writeJSON(w, fail("获取“私信内容”失败"))
		return
	}
	defer rows.Close()
	list := []obj{}
	for rows.Next() {
		var id, sid, rid int64
		var content string
		var t time.Time
		var viewed, md bool
		if rows.Scan(&id, &sid, &rid, &content, &t, &viewed, &md) == nil {
			list = append(list, obj{"id": id, "sender_id": sid, "receiver_id": rid, "content": content,
				"created_at": isoTime(t), "viewed": boolInt(viewed), "is_markdown": boolInt(md)})
		}
	}
	sort.Slice(list, func(i, j int) bool { return list[i]["id"].(int64) < list[j]["id"].(int64) })
	talk := publicUser(peer, a.isFollowing(ctx, me, uid))
	writeJSON(w, obj{"success": true, "talkTo": talk, "msgArray": list})
}

func (a *App) apiMessageSend(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	me := currentUser(r)
	var body struct {
		ReceiverUID flexInt `json:"receiverUid"`
		Content     string  `json:"content"`
		Markdown    bool    `json:"markdown"`
	}
	if decodeJSON(r, &body) != nil || !body.ReceiverUID.Valid {
		writeJSON(w, fail("请求格式错误"))
		return
	}
	if strings.TrimSpace(body.Content) == "" {
		writeJSON(w, fail("不能发送空内容"))
		return
	}
	if utf8.RuneCountInString(body.Content) > 5000 {
		writeJSON(w, fail("内容过长"))
		return
	}
	to := body.ReceiverUID.V
	if to == me.ID {
		writeJSON(w, fail("不能给自己发私信"))
		return
	}
	var exists bool
	if a.db.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM members WHERE id=$1)`, to).Scan(&exists); !exists {
		writeJSON(w, fail("用户不存在"))
		return
	}
	if a.isBlockedBy(ctx, to, me.ID) {
		writeJSON(w, fail("对方拒绝接收你的私信"))
		return
	}
	if me.Suspended() {
		writeJSON(w, fail("你已被禁言"))
		return
	}
	if !a.rateLimit(ctx, "msg:"+itoa(me.ID), 20, time.Minute) {
		writeJSON(w, fail("发送过于频繁，请稍后再试"))
		return
	}
	if _, err := a.db.Exec(ctx, `INSERT INTO messages (sender_id, receiver_id, content, is_markdown) VALUES ($1,$2,$3,$4)`,
		me.ID, to, body.Content, body.Markdown); err != nil {
		writeJSON(w, fail("发送失败"))
		return
	}
	writeJSON(w, ok(nil))
}

func (a *App) apiMessageMark(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	me := currentUser(r)
	if r.URL.Query().Get("all") == "true" {
		a.db.Exec(ctx, `UPDATE messages SET viewed=true WHERE receiver_id=$1 AND NOT viewed`, me.ID)
		writeJSON(w, ok(nil))
		return
	}
	var body map[string]any
	if decodeJSON(r, &body) != nil {
		writeJSON(w, fail("请求格式错误"))
		return
	}
	if ids := idList(body["messages"]); len(ids) > 0 {
		a.db.Exec(ctx, `UPDATE messages SET viewed=true WHERE receiver_id=$1 AND id=ANY($2)`, me.ID, ids)
	}
	writeJSON(w, ok(nil))
}
