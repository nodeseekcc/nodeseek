package app

import (
	"html/template"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// Phase 2 of the next UI: the data and small endpoints the interactive
// pages (sign-in, register, editor, thread actions) need.

// nextFloor describes one floor of the current page for thread.ts. The raw
// markdown is only sent for floors the viewer may edit.
type nextFloor struct {
	Floor  int     `json:"f"`
	UID    int64   `json:"uid"`
	Name   string  `json:"name"`
	Mine   bool    `json:"mine,omitempty"`
	Pinned bool    `json:"pinned,omitempty"`
	MD     *string `json:"md,omitempty"`
}

type nextThread struct {
	PostID    int64               `json:"postId"`
	Page      int                 `json:"page"`
	Title     string              `json:"title"`
	Rank      int                 `json:"rank"`
	Locked    bool                `json:"locked"`
	Me        int64               `json:"me"`
	Admin     bool                `json:"admin"`
	MaxRank   int                 `json:"maxRank"`
	OP        int64               `json:"op"`
	Collected bool                `json:"collected"`
	Floors    map[int64]nextFloor `json:"floors"`
}

func threadJSON(me *Member, post *Post, pd *postData) template.JS {
	t := nextThread{
		PostID: pd.PostID, Page: pd.PostPage, Title: pd.Title, Rank: post.Rank, Locked: post.Locked,
		OP: post.MemberID, Collected: pd.Collected, Floors: map[int64]nextFloor{},
	}
	if me != nil {
		t.Me, t.Admin, t.MaxRank = me.ID, me.Admin(), me.Rank()
	}
	for i := range pd.Comments {
		c := &pd.Comments[i]
		f := nextFloor{Floor: c.FloorIndex, UID: c.Poster.UID, Name: c.Poster.Name, Mine: c.Poster.IsMe, Pinned: c.Pined}
		if me != nil && (c.Poster.IsMe || me.Admin()) && c.Markdown != "" {
			md := c.Markdown
			f.MD = &md
		}
		t.Floors[c.CommentID] = f
	}
	return ldJSON(t)
}

// renderName picks the next template for pages that the classic UI renders
// through the shared "blank" shell.
func (a *App) renderName(r *http.Request, pageType, classic string) string {
	if a.nextUI(r) && a.tplNext[pageType] != nil {
		return pageType
	}
	return classic
}

// apiNextPreview renders markdown for the editor's preview tab.
func (a *App) apiNextPreview(w http.ResponseWriter, r *http.Request) {
	me := currentUser(r)
	var body struct {
		Content string `json:"content"`
	}
	if decodeJSON(r, &body) != nil {
		writeJSON(w, fail("请求格式错误"))
		return
	}
	if len(body.Content) > maxContentLen*4 {
		writeJSON(w, fail("内容过长"))
		return
	}
	if !a.rateLimit(r.Context(), "mdprev:"+itoa(me.ID), 60, time.Minute) {
		writeJSON(w, fail("预览过于频繁，请稍后再试"))
		return
	}
	html, err := a.md.Render(body.Content)
	if err != nil {
		writeJSON(w, fail("预览失败"))
		return
	}
	writeJSON(w, obj{"success": true, "html": html})
}

type stickerItem struct {
	Code  string `json:"code"`
	Src   string `json:"src"`
	Video bool   `json:"video,omitempty"`
}

type stickerGroup struct {
	Name  string        `json:"name"`
	Label string        `json:"label"`
	Items []stickerItem `json:"items"`
}

var stickerGroups = []struct{ name, label string }{
	{"xhj", "小黄鸡"}, {"ac", "AC娘"}, {"yct", "洋葱头"}, {"emoji", "Emoji"},
}

var (
	stickerOnce sync.Once
	stickerList []stickerGroup
)

// apiNextStickers lists the sticker images the deployer put under
// static/image/sticker/<group>/. Codes match the markdown syntax :xhj001:.
func (a *App) apiNextStickers(w http.ResponseWriter, r *http.Request) {
	stickerOnce.Do(func() {
		stickerList = []stickerGroup{}
		for _, g := range stickerGroups {
			dir := filepath.Join(a.cfg.PublicDir, "static", "image", "sticker", g.name)
			ents, err := os.ReadDir(dir)
			if err != nil {
				continue
			}
			grp := stickerGroup{Name: g.name, Label: g.label, Items: []stickerItem{}}
			for _, e := range ents {
				n := e.Name()
				ext := filepath.Ext(n)
				base := strings.TrimSuffix(n, ext)
				switch ext {
				case ".png", ".gif", ".jpg", ".webp":
					grp.Items = append(grp.Items, stickerItem{Code: g.name + base, Src: "/static/image/sticker/" + g.name + "/" + n})
				case ".webm":
					grp.Items = append(grp.Items, stickerItem{Code: g.name + base, Src: "/static/image/sticker/" + g.name + "/" + n, Video: true})
				}
			}
			sort.Slice(grp.Items, func(i, j int) bool { return grp.Items[i].Code < grp.Items[j].Code })
			if len(grp.Items) > 0 {
				stickerList = append(stickerList, grp)
			}
		}
	})
	w.Header().Set("Cache-Control", "public, max-age=3600")
	writeJSON(w, obj{"success": true, "groups": stickerList})
}
