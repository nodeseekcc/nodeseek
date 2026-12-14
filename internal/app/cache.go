package app

import (
	"context"
	"encoding/json"
	"time"
)

const cacheTTL = 30 * time.Second

func (a *App) loadCategories(ctx context.Context) {
	rows, err := a.db.Query(ctx, `SELECT key, cn_text, icon, description, show_in_nav, admin_only, customizable,
		show_in_index, login_required, post_fee FROM categories ORDER BY sort, key`)
	if err != nil {
		return
	}
	defer rows.Close()
	var cats []Category
	for rows.Next() {
		var c Category
		if rows.Scan(&c.Key, &c.CnText, &c.Icon, &c.Description, &c.ShowInNav, &c.AdminOnly, &c.Customizable,
			&c.ShowInIndex, &c.LoginRequired, &c.PostFee) == nil {
			cats = append(cats, c)
		}
	}
	m := map[string]*Category{}
	for i := range cats {
		m[cats[i].Key] = &cats[i]
	}
	a.catMu.Lock()
	a.cats, a.catMap, a.catTime = cats, m, time.Now()
	a.catMu.Unlock()
}

func (a *App) categories() []Category {
	a.catMu.RLock()
	stale := time.Since(a.catTime) > cacheTTL
	cats := a.cats
	a.catMu.RUnlock()
	if stale || cats == nil {
		a.loadCategories(context.Background())
		a.catMu.RLock()
		cats = a.cats
		a.catMu.RUnlock()
	}
	return cats
}

func (a *App) category(key string) *Category {
	a.categories()
	a.catMu.RLock()
	defer a.catMu.RUnlock()
	if c, ok := a.catMap[key]; ok {
		cc := *c
		return &cc
	}
	return nil
}

func filterCats(cats []Category, keep func(*Category) bool) []Category {
	out := make([]Category, 0, len(cats))
	for i := range cats {
		if keep(&cats[i]) {
			out = append(out, cats[i])
		}
	}
	return out
}

// visibleCategories: anonymous visitors do not see login-only categories.
func (a *App) visibleCategories(me *Member) []Category {
	return filterCats(a.categories(), func(c *Category) bool { return me != nil || !c.LoginRequired })
}

func (a *App) loadSettings(ctx context.Context) {
	rows, err := a.db.Query(ctx, `SELECT key, value, updated_at FROM site_settings`)
	if err != nil {
		return
	}
	defer rows.Close()
	m := map[string]settingVal{}
	for rows.Next() {
		var k string
		var v settingVal
		if rows.Scan(&k, &v.Value, &v.Updated) == nil {
			m[k] = v
		}
	}
	a.setMu.Lock()
	a.settings, a.setTime = m, time.Now()
	a.setMu.Unlock()
}

func (a *App) settingRaw(ctx context.Context, key string) settingVal {
	a.setMu.RLock()
	stale := time.Since(a.setTime) > cacheTTL || a.settings == nil
	a.setMu.RUnlock()
	if stale {
		a.loadSettings(ctx)
	}
	a.setMu.RLock()
	defer a.setMu.RUnlock()
	return a.settings[key]
}

func (a *App) setting(ctx context.Context, key string) string { return a.settingRaw(ctx, key).Value }

func (a *App) settingVersion(ctx context.Context, key string) int64 {
	return a.settingRaw(ctx, key).Updated.UnixMilli()
}

func (a *App) stats(ctx context.Context) *Stats {
	if b, err := a.rdb.Get(ctx, "cache:stats").Bytes(); err == nil {
		var s Stats
		if json.Unmarshal(b, &s) == nil {
			return &s
		}
	}
	s := &Stats{NewMembersA: []NewMember{}, NewMembersB: []NewMember{}}
	a.db.QueryRow(ctx, `SELECT count(*) FROM members`).Scan(&s.MemberCount)
	rows, err := a.db.Query(ctx, `SELECT id, name FROM members ORDER BY id DESC LIMIT 8`)
	if err == nil {
		i := 0
		for rows.Next() {
			var m NewMember
			if rows.Scan(&m.ID, &m.Name) == nil {
				m.Short = truncRunes(m.Name, 12)
				if i < 4 {
					s.NewMembersA = append(s.NewMembersA, m)
				} else {
					s.NewMembersB = append(s.NewMembersB, m)
				}
				i++
			}
		}
		rows.Close()
	}
	if b, err := json.Marshal(s); err == nil {
		a.rdb.Set(ctx, "cache:stats", b, time.Minute)
	}
	return s
}

func (a *App) invalidateStats(ctx context.Context) { a.rdb.Del(ctx, "cache:stats") }

func (a *App) unreadCount(ctx context.Context, uid int64) unread {
	var u unread
	a.db.QueryRow(ctx, `SELECT
		(SELECT count(*) FROM notifications WHERE member_id=$1 AND kind='reply' AND NOT viewed),
		(SELECT count(*) FROM notifications WHERE member_id=$1 AND kind='atme' AND NOT viewed),
		(SELECT count(*) FROM messages WHERE receiver_id=$1 AND NOT viewed)`, uid).Scan(&u.Reply, &u.AtMe, &u.Message)
	u.All = u.Reply + u.AtMe + u.Message
	return u
}

func (a *App) prefBool(ctx context.Context, uid int64, key string) (bool, bool) {
	var v bool
	err := a.db.QueryRow(ctx, `SELECT value::boolean FROM preferences WHERE member_id=$1 AND key=$2 AND jsonb_typeof(value)='boolean'`, uid, key).Scan(&v)
	return v, err == nil
}

// blockedSet returns ids the viewer blocked (their content is flagged).
func (a *App) blockedSet(ctx context.Context, me *Member) map[int64]bool {
	out := map[int64]bool{}
	if me == nil {
		return out
	}
	rows, err := a.db.Query(ctx, `SELECT blocked_id FROM block_list WHERE member_id=$1`, me.ID)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		if rows.Scan(&id) == nil {
			out[id] = true
		}
	}
	return out
}

// Promotion is an image link the admins place in the sidebar.
type Promotion struct {
	Target, Img, Title string
}

func (a *App) promotions(ctx context.Context) []Promotion {
	var out []Promotion
	if b, err := a.rdb.Get(ctx, "cache:promotions").Bytes(); err == nil && json.Unmarshal(b, &out) == nil {
		return out
	}
	out = []Promotion{}
	rows, err := a.db.Query(ctx, `SELECT target, img, title FROM promotions WHERE enabled ORDER BY sort, id`)
	if err != nil {
		return nil
	}
	defer rows.Close()
	for rows.Next() {
		var p Promotion
		if rows.Scan(&p.Target, &p.Img, &p.Title) == nil {
			out = append(out, p)
		}
	}
	if b, err := json.Marshal(out); err == nil {
		a.rdb.Set(ctx, "cache:promotions", b, time.Minute)
	}
	return out
}
