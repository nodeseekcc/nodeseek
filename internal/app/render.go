package app

import (
	"html/template"
	"io/fs"
	"net/http"
	"os"
	"strings"
	"time"
)

func (a *App) templateFS() fs.FS {
	if a.cfg.TemplateDir != "" {
		return os.DirFS(a.cfg.TemplateDir)
	}
	return a.embeddedTemplates
}

// ---- page model ---------------------------------------------------------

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
	UISwitch                              bool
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
	Mobile                  bool
	PageType                string
	NavCategories           []Category
	CurrentCategory         string
	LeftCategories          []Category
	RightCategories         []Category
	Stats                   *Stats
	Promotions              []Promotion
	FooterFriends           []FriendLink
	Year                    int
	Data                    any
	View                    *pageView

	cfg pageConfig
}

type unread struct {
	Message int `json:"message"`
	AtMe    int `json:"atMe"`
	Reply   int `json:"reply"`
	All     int `json:"all"`
}

// pageConfig carries handler data that render picks up for the view model.
type pageConfig struct {
	Unread       int // all unread notifications of the signed-in user
	RotateTopics *[]rotateTopic
	PostData     *postData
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
		if strings.TrimSpace(me.CustomStyle) != "" && canCustomStyle(me) {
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

	if me != nil {
		p.cfg.Unread = a.unreadCount(ctx, me.ID).All
	}
	return p
}

// threeCol adds the community and promotion cards to the sidebar (hidden on phones).
func (p *Page) threeCol(a *App, r *http.Request) {
	if !p.Mobile {
		p.Stats = a.stats(r.Context())
		p.Promotions = a.promotions(r.Context())
	}
}

const defaultDescription = "Nodeseek is a place for people who love web development, hosting, vps / server and other geek things"

func (a *App) renderPage(w http.ResponseWriter, r *http.Request, name string, p *Page) {
	a.render(w, r, name, p, 0)
}
