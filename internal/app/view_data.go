package app

import (
	"encoding/json"
	"html/template"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/pquerna/otp/totp"
)

// Page data loaded at render time: notification centre, private messages,
// settings and the account pages. Both pages are rendered on the server; settings.ts and
// inbox.ts only send the writes.

type notifyItem struct {
	ID      int64
	Unread  bool
	UID     int64
	Name    string
	Title   string
	URL     string
	Snippet string
	Time    time.Time
}

type convItem struct {
	PeerID   int64
	PeerName string
	Last     string
	FromMe   bool
	Unread   int
	Time     time.Time
}

type msgView struct {
	ID   int64
	Mine bool
	HTML template.HTML
	Text string
	Time time.Time
}

type notifyView struct {
	Tab       string // reply, atme or message
	Count     unread
	Items     []notifyItem
	Convs     []convItem
	Peer      *Member
	Messages  []msgView
	UnreadIDs string // comma-separated ids of unread messages in the open conversation
}

type homeCat struct {
	Key, Name string
	Show      bool
}

type blockedUser struct {
	ID   int64
	Name string
}

type settingsView struct {
	Me        *Member
	Email     string
	Bio       string
	Signature string
	Readme    string
	Home      []homeCat
	Blocked   []blockedUser
	TGEnabled bool
	TGName    string // @username or first name of the bound Telegram account
	Style     string // custom CSS
	CanStyle  bool
	Festive   *bool // nil when the site has no festive style
}

var blockTagRe = regexp.MustCompile(`(?i)</?(p|br|li|ul|ol|div|h[1-6]|blockquote|pre|tr|table)\b[^>]*>`)

// snippetText turns rendered HTML into one line of text: block boundaries
// become spaces, inline tags disappear and runs of whitespace collapse.
func snippetText(html string) string {
	s := blockTagRe.ReplaceAllString(html, " ")
	s = tagRe.ReplaceAllString(s, "")
	s = strings.NewReplacer("&lt;", "<", "&gt;", ">", "&amp;", "&", "&quot;", `"`, "&#39;", "'").Replace(s)
	return strings.Join(strings.Fields(s), " ")
}

// loadPageData fills page-specific data that only the next templates use.
// It returns false when it already answered the request (a redirect).
func (a *App) loadPageData(w http.ResponseWriter, r *http.Request, name string, nv *pageView) bool {
	switch name {
	case "progress", "credit", "fans", "invite", "stardust-list", "ruling":
		if currentUser(r) == nil && !(name == "stardust-list" && r.URL.Query().Has("member_id")) {
			http.Redirect(w, r, "/signIn.html?redirect="+url.QueryEscape(r.URL.RequestURI()), http.StatusFound)
			return false
		}
	case "notification", "setting":
		me := currentUser(r)
		if me == nil {
			http.Redirect(w, r, "/signIn.html?redirect="+url.QueryEscape(r.URL.RequestURI()), http.StatusFound)
			return false
		}
		if name == "notification" {
			nv.Notify = a.loadNotify(r, me)
		} else {
			nv.Settings = a.loadSettingsView(r, me)
		}
	}
	return true
}

func (a *App) loadNotify(r *http.Request, me *Member) *notifyView {
	ctx := r.Context()
	q := r.URL.Query()
	v := &notifyView{Tab: q.Get("tab"), Count: a.unreadCount(ctx, me.ID)}
	if v.Tab != "atme" && v.Tab != "message" {
		v.Tab = "reply"
	}
	if v.Tab != "message" {
		rows, err := a.db.Query(ctx, `SELECT n.id, n.viewed, n.floor_id, n.created_at, n.commenter_id, m.name, p.title, n.post_id, COALESCE(c.html, '')
			FROM notifications n JOIN members m ON m.id=n.commenter_id JOIN posts p ON p.id=n.post_id
			LEFT JOIN comments c ON c.id=n.comment_id AND NOT c.deleted AND NOT c.hidden
			WHERE n.member_id=$1 AND n.kind=$2 AND NOT p.deleted ORDER BY n.id DESC LIMIT 50`, me.ID, v.Tab)
		if err == nil {
			for rows.Next() {
				var it notifyItem
				var viewed bool
				var floor int
				var pid int64
				var html string
				if rows.Scan(&it.ID, &viewed, &floor, &it.Time, &it.UID, &it.Name, &it.Title, &pid, &html) == nil {
					it.Unread = !viewed
					it.URL = "/post-" + itoa(pid) + "-" + strconv.Itoa(pageOfFloor(floor)) + "#" + strconv.Itoa(floor)
					it.Snippet = truncRunes(snippetText(html), 140)
					v.Items = append(v.Items, it)
				}
			}
			rows.Close()
		}
		return v
	}

	peer, _ := strconv.ParseInt(q.Get("to"), 10, 64)
	if peer > 0 && peer != me.ID {
		if m, err := a.loadMember(ctx, peer); err == nil && m != nil {
			v.Peer = m
			rows, err := a.db.Query(ctx, `SELECT id, sender_id, content, created_at, viewed, is_markdown FROM (
				SELECT * FROM messages WHERE (sender_id=$1 AND receiver_id=$2) OR (sender_id=$2 AND receiver_id=$1)
				ORDER BY id DESC LIMIT 200) x ORDER BY id`, me.ID, peer)
			if err == nil {
				var unreadIDs []string
				for rows.Next() {
					var mv msgView
					var sender int64
					var content string
					var viewed, md bool
					if rows.Scan(&mv.ID, &sender, &content, &mv.Time, &viewed, &md) != nil {
						continue
					}
					mv.Mine = sender == me.ID
					if md {
						if h, err := a.md.Render(content); err == nil {
							mv.HTML = template.HTML(h)
						}
					}
					if mv.HTML == "" {
						mv.Text = content
					}
					if !mv.Mine && !viewed {
						unreadIDs = append(unreadIDs, itoa(mv.ID))
					}
					v.Messages = append(v.Messages, mv)
				}
				rows.Close()
				v.UnreadIDs = strings.Join(unreadIDs, ",")
			}
		}
	}

	rows, err := a.db.Query(ctx, `SELECT x.sender_id, x.receiver_id, x.content, x.created_at, s.name, rc.name FROM (
			SELECT DISTINCT ON (LEAST(sender_id, receiver_id), GREATEST(sender_id, receiver_id)) *
			FROM messages WHERE sender_id=$1 OR receiver_id=$1
			ORDER BY LEAST(sender_id, receiver_id), GREATEST(sender_id, receiver_id), id DESC) x
		JOIN members s ON s.id=x.sender_id JOIN members rc ON rc.id=x.receiver_id
		ORDER BY x.id DESC LIMIT 100`, me.ID)
	if err != nil {
		return v
	}
	unreadBy := map[int64]int{}
	if ur, err := a.db.Query(ctx, `SELECT sender_id, count(*) FROM messages WHERE receiver_id=$1 AND NOT viewed GROUP BY sender_id`, me.ID); err == nil {
		for ur.Next() {
			var id int64
			var n int
			if ur.Scan(&id, &n) == nil {
				unreadBy[id] = n
			}
		}
		ur.Close()
	}
	defer rows.Close()
	for rows.Next() {
		var sid, rid int64
		var c convItem
		var sname, rname string
		if rows.Scan(&sid, &rid, &c.Last, &c.Time, &sname, &rname) != nil {
			continue
		}
		c.FromMe = sid == me.ID
		if c.FromMe {
			c.PeerID, c.PeerName = rid, rname
		} else {
			c.PeerID, c.PeerName = sid, sname
		}
		c.Last = truncRunes(strings.Join(strings.Fields(c.Last), " "), 80)
		c.Unread = unreadBy[c.PeerID]
		v.Convs = append(v.Convs, c)
	}
	return v
}

func (a *App) loadSettingsView(r *http.Request, me *Member) *settingsView {
	ctx := r.Context()
	v := &settingsView{Me: me, TGEnabled: a.cfg.TelegramBotID != "" && a.cfg.TelegramBotToken != "",
		Bio: derefStr(me.Bio), Signature: derefStr(me.Signature), Readme: derefStr(me.Readme),
		Style: me.CustomStyle, CanStyle: canCustomStyle(me)}
	if me.TelegramID != nil {
		var d struct {
			Username  string `json:"username"`
			FirstName string `json:"first_name"`
		}
		var raw []byte
		if a.db.QueryRow(ctx, `SELECT telegram_detail FROM members WHERE id=$1`, me.ID).Scan(&raw) == nil && json.Unmarshal(raw, &d) == nil {
			if d.Username != "" {
				v.TGName = "@" + d.Username
			} else {
				v.TGName = d.FirstName
			}
		}
	}
	if strings.TrimSpace(a.setting(ctx, "festive_css")) != "" {
		on := true
		if b, ok := a.prefBool(ctx, me.ID, "enable_festivous_style"); ok {
			on = b
		}
		v.Festive = &on
	}
	if me.Email != nil {
		v.Email = *me.Email
	}
	prefs := map[string]bool{}
	if rows, err := a.db.Query(ctx, `SELECT category, show_in_index FROM homepage_prefs WHERE member_id=$1`, me.ID); err == nil {
		for rows.Next() {
			var k string
			var b bool
			if rows.Scan(&k, &b) == nil {
				prefs[k] = b
			}
		}
		rows.Close()
	}
	for _, c := range a.categories() {
		if !c.Customizable {
			continue
		}
		show, ok := prefs[c.Key]
		if !ok {
			show = c.ShowInIndex
		}
		v.Home = append(v.Home, homeCat{Key: c.Key, Name: c.CnText, Show: show})
	}
	if rows, err := a.db.Query(ctx, `SELECT b.blocked_id, m.name FROM block_list b JOIN members m ON m.id=b.blocked_id
		WHERE b.member_id=$1 ORDER BY b.created_at DESC`, me.ID); err == nil {
		for rows.Next() {
			var b blockedUser
			if rows.Scan(&b.ID, &b.Name) == nil {
				v.Blocked = append(v.Blocked, b)
			}
		}
		rows.Close()
	}
	return v
}

// ---- two-factor setup with confirmation ------------------------------------
//
// /api/account/otp "create" turns 2FA on before the user has scanned the
// code. The settings page uses these two endpoints instead: the new secret
// stays pending in Redis until the user proves it works with a code.

func (a *App) apiOtpBegin(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	me := currentUser(r)
	var body struct {
		Password string `json:"password"`
	}
	if decodeJSON(r, &body) != nil {
		writeJSON(w, fail("请求格式错误"))
		return
	}
	if !a.rateLimit(ctx, "otpbegin:"+itoa(me.ID), 10, 10*time.Minute) {
		writeJSON(w, fail("尝试次数过多，请稍后再试"))
		return
	}
	if !checkPassword(me.PasswordHash, body.Password) {
		writeJSON(w, fail("密码错误"))
		return
	}
	if me.OTPEnabled {
		writeJSON(w, fail("两步验证已开启"))
		return
	}
	key, err := totp.Generate(totp.GenerateOpts{Issuer: a.cfg.SiteName, AccountName: me.Name})
	if err != nil {
		writeJSON(w, fail("生成失败"))
		return
	}
	if err := a.rdb.Set(ctx, "otppending:"+itoa(me.ID), key.Secret(), 15*time.Minute).Err(); err != nil {
		writeJSON(w, fail("服务器错误"))
		return
	}
	writeJSON(w, obj{"success": true, "secret": key.Secret(), "uri": key.URL()})
}

func (a *App) apiOtpConfirm(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	me := currentUser(r)
	var body struct {
		Code string `json:"code"`
	}
	if decodeJSON(r, &body) != nil {
		writeJSON(w, fail("请求格式错误"))
		return
	}
	if !a.rateLimit(ctx, "otp:"+itoa(me.ID), 10, 10*time.Minute) {
		writeJSON(w, fail("尝试次数过多，请稍后再试"))
		return
	}
	secret, err := a.rdb.Get(ctx, "otppending:"+itoa(me.ID)).Result()
	if err != nil || secret == "" {
		writeJSON(w, fail("设置已过期，请重新开始"))
		return
	}
	if !totp.Validate(strings.TrimSpace(body.Code), secret) {
		writeJSON(w, fail("验证码错误，请检查手机时间是否准确"))
		return
	}
	if _, err := a.db.Exec(ctx, `UPDATE members SET otp_secret=$2, otp_enabled=true WHERE id=$1`, me.ID, secret); err != nil {
		writeJSON(w, fail("保存失败"))
		return
	}
	a.rdb.Del(ctx, "otppending:"+itoa(me.ID))
	writeJSON(w, ok(nil))
}
