package app

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"html/template"
	"io/fs"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// emptyComment is Vue's SSR marker for a falsy v-if. html/template strips
// comments from template text, so templates spell it literally and it is
// rewritten into a function call that yields trusted HTML.
const emptyComment = "<!---->"

var baseFuncs = template.FuncMap{
	"vc":     func() template.HTML { return emptyComment },
	"slots":  func() []int { return []int{1, 2, 3, 4, 5, 6, 7, 8} },
	"slots4": func() []int { return []int{1, 2, 3, 4} },
	"catPanel": func(cats []Category, current string) map[string]any {
		return map[string]any{"Cats": cats, "Current": current}
	},
}

// loadTemplates parses layout/partials/standalone once and clones the set
// for every page template so pages can override blocks independently.
func loadTemplates(fsys fs.FS) (map[string]*template.Template, error) {
	read := func(name string) (string, error) {
		b, err := fs.ReadFile(fsys, name)
		if err != nil {
			return "", err
		}
		return strings.ReplaceAll(string(b), emptyComment, "{{vc}}"), nil
	}
	base := template.New("base").Funcs(baseFuncs)
	for _, n := range []string{"layout.tmpl", "partials.tmpl", "standalone.tmpl"} {
		src, err := read(n)
		if err != nil {
			return nil, err
		}
		if _, err := base.New(n).Parse(src); err != nil {
			return nil, err
		}
	}
	pages, err := fs.Glob(fsys, "pages/*.tmpl")
	if err != nil {
		return nil, err
	}
	out := map[string]*template.Template{}
	for _, p := range pages {
		src, err := read(p)
		if err != nil {
			return nil, err
		}
		t, err := base.Clone()
		if err != nil {
			return nil, err
		}
		if _, err := t.New(p).Parse(src); err != nil {
			return nil, err
		}
		out[strings.TrimSuffix(filepath.Base(p), ".tmpl")] = t
	}
	return out, nil
}

func (a *App) templateFS() fs.FS {
	if a.cfg.TemplateDir != "" {
		return os.DirFS(a.cfg.TemplateDir)
	}
	return a.embeddedTemplates
}

// ---- page model ---------------------------------------------------------

type Layout struct {
	Body          bool // three-column #nsk-body
	LeftPanel     bool
	RightPanel    bool
	EditorModules bool
	Stardust      bool
	Vote          bool
	Scripts       []template.HTML
}

type FriendSite struct{ URL, Name, Short string }

type SiteInfo struct {
	Name, Host, Twitter                   string
	HeadExtra, BodyExtra                  template.HTML
	RSSURL                                string
	ProviderRulePost, PremiumPost, AdPost int64
	TelegramChannel, TelegramGroup        string
	TelegramContact, TelegramHandle       string
	ContactEmail                          string
	CopyrightStart                        int
	FriendSite                            *FriendSite
	LoaderJS                              string // entry bundle path, see prepareTurnstileAsset
}

type NewMember struct {
	ID    int64  `json:"id"`
	Name  string `json:"name"`
	Short string `json:"short"`
}

type Stats struct {
	MemberCount int         `json:"count"`
	NewMembersA []NewMember `json:"a"`
	NewMembersB []NewMember `json:"b"`
}

type FriendLink struct {
	Name, URL, Icon string
}

type Page struct {
	Title, URL, Description string
	NoIndex                 bool
	Site                    *SiteInfo
	FestiveCSS              template.CSS
	AppendCSSVersion        int64
	UserStyleURL            string
	User                    *Member
	IsAdmin                 bool
	Dark, Mobile            bool
	L                       Layout
	PageType                string
	ConfigB64               template.JS
	NavCategories           []Category
	CurrentCategory         string
	LeftCategories          []Category
	RightCategories         []Category
	Stats                   *Stats
	MountID                 string
	MountSlot               int
	LeftMountSlot           int
	ShowFriendCol           bool
	FooterFriends           []FriendLink
	Year                    int
	Data                    any
	Next                    *nextView

	cfg pageConfig
}

type unread struct {
	Message int `json:"message"`
	AtMe    int `json:"atMe"`
	Reply   int `json:"reply"`
	All     int `json:"all"`
}

type configUser struct {
	MemberID        int64   `json:"member_id"`
	MemberName      string  `json:"member_name"`
	IsAdmin         bool    `json:"isAdmin"`
	Rank            int     `json:"rank"`
	Coin            int     `json:"coin"`
	Stardust        int     `json:"stardust"`
	Bio             *string `json:"bio"`
	CreatedAt       string  `json:"created_at"`
	Roles           []Role  `json:"roles"`
	NPost           int     `json:"nPost"`
	NComment        int     `json:"nComment"`
	Follows         int     `json:"follows"`
	Fans            int     `json:"fans"`
	CollectionCount int     `json:"collectionCount"`
	UnViewedCount   unread  `json:"unViewedCount"`
}

// settingUser is the only variant that carries private contact data.
type settingUser struct {
	MemberID   int64   `json:"member_id"`
	MemberName string  `json:"member_name"`
	Email      *string `json:"email"`
	Phone      *string `json:"phone"`
	IsAdmin    bool    `json:"isAdmin"`
	Rank       int     `json:"rank"`
	Coin       int     `json:"coin"`
	Stardust   int     `json:"stardust"`
	Bio        *string `json:"bio"`
	CreatedAt  string  `json:"created_at"`
	TelegramID *int64  `json:"telegram_id"`
	Roles      []Role  `json:"roles"`
}

type pageConfig struct {
	PageType            string         `json:"pageType"`
	User                any            `json:"user"`
	AllCategory         []Category     `json:"allCategory"`
	RotateTopics        *[]rotateTopic `json:"rotateTopics,omitempty"`
	PostData            *postData      `json:"postData,omitempty"`
	CommmentPerPage     int            `json:"commmentPerPage"`
	EnableCustomedStyle bool           `json:"enableCustomedStyle"`
}

func rolesOrEmpty(r []Role) []Role {
	if r == nil {
		return []Role{}
	}
	return r
}

// newPage builds the common page skeleton for the current request.
func (a *App) newPage(r *http.Request, pageType, title string) *Page {
	ctx := r.Context()
	me := currentUser(r)
	p := &Page{
		Title:       title,
		URL:         a.cfg.SiteURL + r.URL.RequestURI(),
		Description: defaultDescription,
		Site:        a.site,
		User:        me,
		IsAdmin:     me.Admin(),
		Dark:        isDark(r),
		Mobile:      isMobile(r),
		PageType:    pageType,
		Year:        time.Now().In(cst).Year(),
	}
	p.FestiveCSS = template.CSS(a.setting(ctx, "festive_css"))
	if me != nil {
		if v, ok := a.prefBool(ctx, me.ID, "enable_festivous_style"); ok && !v {
			p.FestiveCSS = ""
		}
		p.AppendCSSVersion = a.settingVersion(ctx, "append_css")
		if strings.TrimSpace(me.CustomStyle) != "" && (me.Rank() >= 2 || me.HasRole("dev")) {
			var ts int64
			if me.StyleUpdated != nil {
				ts = me.StyleUpdated.UnixMilli()
			}
			p.UserStyleURL = "/userstyle/" + itoa(me.ID) + ".css?last=" + itoa(ts)
		}
	}
	cats := a.categories()
	p.NavCategories = filterCats(cats, func(c *Category) bool { return c.ShowInNav })
	p.RightCategories = a.visibleCategories(me)
	p.LeftCategories = filterCats(p.RightCategories, func(c *Category) bool { return !c.AdminOnly || me.Admin() })

	p.cfg = pageConfig{
		PageType:            pageType,
		AllCategory:         p.RightCategories,
		CommmentPerPage:     commentsPerPage,
		EnableCustomedStyle: true,
	}
	if me != nil {
		if pageType == "setting" {
			p.cfg.User = settingUser{
				MemberID: me.ID, MemberName: me.Name, Email: me.Email, Phone: me.Phone,
				IsAdmin: me.Admin(), Rank: me.Rank(), Coin: me.Coin, Stardust: me.Stardust,
				Bio: me.Bio, CreatedAt: isoTime(me.CreatedAt), TelegramID: me.TelegramID, Roles: rolesOrEmpty(me.Roles),
			}
		} else {
			p.cfg.User = a.fullConfigUser(ctx, me)
		}
	}
	return p
}

func (a *App) fullConfigUser(ctx context.Context, me *Member) configUser {
	return configUser{
		MemberID: me.ID, MemberName: me.Name, IsAdmin: me.Admin(), Rank: me.Rank(),
		Coin: me.Coin, Stardust: me.Stardust, Bio: me.Bio, CreatedAt: isoTime(me.CreatedAt),
		Roles: rolesOrEmpty(me.Roles), NPost: me.NPost, NComment: me.NComment,
		Follows: me.NFollows, Fans: me.NFans, CollectionCount: me.NCollection,
		UnViewedCount: a.unreadCount(ctx, me.ID),
	}
}

// threeCol switches the page to the 3-column layout with side panels.
func (p *Page) threeCol(a *App, r *http.Request) {
	p.L.Body = true
	if !p.Mobile {
		p.L.LeftPanel = true
		p.L.RightPanel = true
		p.Stats = a.stats(r.Context())
	}
}

func (p *Page) script(name string) {
	p.L.Scripts = append(p.L.Scripts, template.HTML(`<script src="/static/js/`+name+`"></script>`))
}

const defaultDescription = "Nodeseek is a place for people who love web development, hosting, vps / server and other geek things"

func (a *App) render(w http.ResponseWriter, r *http.Request, name, entry string, p *Page, status int) {
	t := a.tpl[name]
	if t == nil {
		http.Error(w, "template not found: "+name, 500)
		return
	}
	if p.cfg.PageType != "" || p.cfg.User != nil {
		if p.cfg.AllCategory == nil {
			p.cfg.AllCategory = []Category{}
		}
		b, _ := json.Marshal(p.cfg)
		p.ConfigB64 = template.JS(base64.StdEncoding.EncodeToString(b))
	}
	var buf bytes.Buffer
	if err := t.ExecuteTemplate(&buf, entry, p); err != nil {
		log.Printf("render %s: %v", name, err)
		http.Error(w, "Internal Server Error", 500)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if status != 0 {
		w.WriteHeader(status)
	}
	w.Write(buf.Bytes())
}

func (a *App) renderPage(w http.ResponseWriter, r *http.Request, name string, p *Page) {
	if a.nextUI(r) && a.tplNext[name] != nil {
		a.renderNext(w, r, name, p)
		return
	}
	a.render(w, r, name, "layout", p, 0)
}
