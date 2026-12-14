package app

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
)

// ---- generic table resources --------------------------------------------

type fieldKind int

const (
	fString fieldKind = iota
	fText             // long text
	fURL              // http(s) or site-relative URL
	fInt
	fOptInt // nullable integer (0 / empty => NULL)
	fBool
)

type field struct {
	name     string
	kind     fieldKind
	required bool
	max      int // runes, for strings
}

type resource struct {
	path    string
	table   string
	key     string // primary key column
	keyText bool   // key is user supplied text (categories)
	fields  []field
	order   string
	onWrite func(a *App)
	canDel  func(ctx context.Context, a *App, id string) error
}

var keyRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,31}$`)

var controlResources = []resource{
	{
		path: "friend-links", table: "friend_links", key: "id", order: "sort, id",
		fields: []field{{"name", fString, true, 64}, {"url", fURL, true, 512}, {"icon", fURL, true, 512},
			{"in_footer", fBool, false, 0}, {"sort", fInt, false, 0}},
	},
	{
		path: "providers", table: "providers", key: "id", order: "sort, id",
		fields: []field{{"name", fString, true, 64}, {"member_id", fOptInt, false, 0}, {"logo", fURL, true, 512},
			{"sort", fInt, false, 0}},
	},
	{
		path: "promotions", table: "promotions", key: "id", order: "sort, id",
		fields: []field{{"title", fString, true, 64}, {"target", fURL, true, 512}, {"img", fURL, true, 512},
			{"sort", fInt, false, 0}, {"enabled", fBool, false, 0}},
		onWrite: func(a *App) { a.rdb.Del(context.Background(), "cache:promotions") },
	},
	{
		path: "categories", table: "categories", key: "key", keyText: true, order: "sort, key",
		fields: []field{{"cn_text", fString, true, 16}, {"icon", fString, false, 64}, {"description", fText, false, 500},
			{"show_in_nav", fBool, false, 0}, {"admin_only", fBool, false, 0}, {"customizable", fBool, false, 0},
			{"show_in_index", fBool, false, 0}, {"login_required", fBool, false, 0}, {"post_fee", fInt, false, 0},
			{"sort", fInt, false, 0}},
		onWrite: func(a *App) {
			a.catMu.Lock()
			a.catTime = time.Time{}
			a.catMu.Unlock()
		},
		canDel: func(ctx context.Context, a *App, key string) error {
			var n int
			a.db.QueryRow(ctx, `SELECT count(*) FROM posts WHERE category=$1`, key).Scan(&n)
			if n > 0 {
				return uerr(fmt.Sprintf("该版块下还有%d个帖子，请先移走", n))
			}
			return nil
		},
	},
}

func validLink(s string) bool {
	if strings.HasPrefix(s, "/") && !strings.HasPrefix(s, "//") {
		return true
	}
	u, err := url.Parse(s)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != ""
}

func (res resource) columns() []string {
	cols := []string{res.key}
	for _, f := range res.fields {
		cols = append(cols, f.name)
	}
	return cols
}

func (a *App) apiResourceList(res resource) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		cols := res.columns()
		rows, err := a.db.Query(r.Context(), `SELECT `+strings.Join(cols, ", ")+` FROM `+res.table+` ORDER BY `+res.order)
		if err != nil {
			writeJSON(w, fail("获取失败"))
			return
		}
		defer rows.Close()
		list := []obj{}
		for rows.Next() {
			vals, err := rows.Values()
			if err != nil {
				continue
			}
			o := obj{}
			for i, c := range cols {
				o[c] = vals[i]
			}
			list = append(list, o)
		}
		writeJSON(w, obj{"success": true, "data": list})
	}
}

// parseFields validates the request body against the resource's fields.
func (res resource) parseFields(body map[string]any) ([]any, error) {
	vals := make([]any, len(res.fields))
	for i, f := range res.fields {
		raw, present := body[f.name]
		switch f.kind {
		case fString, fText, fURL:
			s := strings.TrimSpace(fmt.Sprint(nz(raw, "")))
			if f.required && s == "" {
				return nil, uerr(f.name + " 不能为空")
			}
			if f.max > 0 && utf8.RuneCountInString(s) > f.max {
				return nil, uerr(fmt.Sprintf("%s 不能超过%d个字符", f.name, f.max))
			}
			if f.kind == fURL && s != "" && !validLink(s) {
				return nil, uerr(f.name + " 必须是 http(s):// 或 / 开头的地址")
			}
			vals[i] = s
		case fInt, fOptInt:
			s := strings.TrimSpace(fmt.Sprint(nz(raw, "")))
			if s == "" || s == "0" {
				if f.kind == fOptInt {
					vals[i] = nil
				} else {
					vals[i] = 0
				}
				continue
			}
			n, err := strconv.ParseInt(s, 10, 64)
			if err != nil {
				return nil, uerr(f.name + " 必须是整数")
			}
			vals[i] = n
		case fBool:
			b, _ := raw.(bool)
			if !present {
				b = false
			}
			vals[i] = b
		}
	}
	return vals, nil
}

func nz(v any, def any) any {
	if v == nil {
		return def
	}
	return v
}

func (a *App) apiResourceSave(res resource) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		var body map[string]any
		if decodeJSON(r, &body) != nil {
			writeJSON(w, fail("请求格式错误"))
			return
		}
		vals, err := res.parseFields(body)
		if err != nil {
			writeJSON(w, fail(errMessage(err, "参数错误")))
			return
		}
		names := make([]string, len(res.fields))
		for i, f := range res.fields {
			names[i] = f.name
		}
		keyRaw := strings.TrimSpace(fmt.Sprint(nz(body[res.key], "")))
		if res.keyText {
			// categories: the key is chosen by the admin and doubles as the URL slug
			if !keyRe.MatchString(keyRaw) {
				writeJSON(w, fail("key 只能包含小写字母、数字和-"))
				return
			}
			args := append([]any{keyRaw}, vals...)
			ph, set := []string{"$1"}, []string{}
			for i, n := range names {
				ph = append(ph, fmt.Sprintf("$%d", i+2))
				set = append(set, n+"=EXCLUDED."+n)
			}
			_, err = a.db.Exec(ctx, `INSERT INTO `+res.table+` (`+res.key+`, `+strings.Join(names, ", ")+`) VALUES (`+strings.Join(ph, ",")+`)
				ON CONFLICT (`+res.key+`) DO UPDATE SET `+strings.Join(set, ", "), args...)
		} else if keyRaw == "" || keyRaw == "0" {
			ph := []string{}
			for i := range names {
				ph = append(ph, fmt.Sprintf("$%d", i+1))
			}
			_, err = a.db.Exec(ctx, `INSERT INTO `+res.table+` (`+strings.Join(names, ", ")+`) VALUES (`+strings.Join(ph, ",")+`)`, vals...)
		} else {
			id, perr := strconv.ParseInt(keyRaw, 10, 64)
			if perr != nil {
				writeJSON(w, fail("id 错误"))
				return
			}
			set := []string{}
			for i, n := range names {
				set = append(set, fmt.Sprintf("%s=$%d", n, i+2))
			}
			var tag interface{ RowsAffected() int64 }
			tag, err = a.db.Exec(ctx, `UPDATE `+res.table+` SET `+strings.Join(set, ", ")+` WHERE `+res.key+`=$1`, append([]any{id}, vals...)...)
			if err == nil && tag.RowsAffected() == 0 {
				writeJSON(w, fail("记录不存在"))
				return
			}
		}
		if err != nil {
			writeJSON(w, fail("保存失败"))
			return
		}
		if res.onWrite != nil {
			res.onWrite(a)
		}
		a.audit(r, "save_"+res.path, keyRaw, truncRunes(fmt.Sprint(body), 300))
		writeJSON(w, ok(nil))
	}
}

func (a *App) apiResourceDelete(res resource) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		key := chi.URLParam(r, "id")
		var arg any = key
		if !res.keyText {
			id, err := strconv.ParseInt(key, 10, 64)
			if err != nil {
				writeJSON(w, fail("id 错误"))
				return
			}
			arg = id
		}
		if res.canDel != nil {
			if err := res.canDel(ctx, a, key); err != nil {
				writeJSON(w, fail(errMessage(err, "无法删除")))
				return
			}
		}
		if _, err := a.db.Exec(ctx, `DELETE FROM `+res.table+` WHERE `+res.key+`=$1`, arg); err != nil {
			writeJSON(w, fail("删除失败"))
			return
		}
		if res.onWrite != nil {
			res.onWrite(a)
		}
		a.audit(r, "delete_"+res.path, key, "")
		writeJSON(w, ok(nil))
	}
}

// ---- site settings ------------------------------------------------------

var settingKeys = map[string]int{ // key -> max bytes
	"append_css":      200 * 1024,
	"festive_css":     200 * 1024,
	"invite_required": 5,
}

func (a *App) apiSettingsGet(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	a.loadSettings(ctx)
	data := obj{}
	for k := range settingKeys {
		data[k] = a.setting(ctx, k)
	}
	data["invite_required"] = a.setting(ctx, "invite_required") == "true"
	writeJSON(w, obj{"success": true, "data": data})
}

func (a *App) apiSettingsSet(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var body map[string]any
	if decodeJSON(r, &body) != nil {
		writeJSON(w, fail("请求格式错误"))
		return
	}
	err := a.withTx(ctx, func(tx pgx.Tx) error {
		for k, v := range body {
			max, known := settingKeys[k]
			if !known {
				return uerr("未知设置项 " + k)
			}
			var s string
			if b, isBool := v.(bool); isBool {
				s = strconv.FormatBool(b)
			} else {
				s = fmt.Sprint(nz(v, ""))
			}
			if k == "invite_required" && s != "true" && s != "false" {
				return uerr("invite_required 必须是布尔值")
			}
			if len(s) > max {
				return uerr(k + " 过长")
			}
			if _, err := tx.Exec(ctx, `INSERT INTO site_settings (key, value, updated_at) VALUES ($1,$2,now())
				ON CONFLICT (key) DO UPDATE SET value=EXCLUDED.value, updated_at=now()`, k, s); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		writeJSON(w, fail(errMessage(err, "保存失败")))
		return
	}
	a.invalidateSettings()
	keys := []string{}
	for k := range body {
		keys = append(keys, k)
	}
	a.audit(r, "save_settings", strings.Join(keys, ","), "")
	writeJSON(w, ok(nil))
}

func (a *App) invalidateSettings() {
	a.setMu.Lock()
	a.setTime = time.Time{}
	a.setMu.Unlock()
}

