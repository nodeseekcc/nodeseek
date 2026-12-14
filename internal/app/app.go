// Package app implements the NodeSeek-compatible web application.
package app

import (
	"context"
	"html/template"
	"io/fs"
	"log"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"

	"nodeseek/internal/config"
	"nodeseek/internal/markdown"
)

type App struct {
	cfg  *config.Config
	warp *warpEgress
	ns   *http.Client
	db   *pgxpool.Pool
	rdb  *redis.Client
	md   *markdown.Renderer

	embeddedTemplates fs.FS
	tpl               map[string]*template.Template
	frontendAssets    *frontendAssets
	site              *SiteInfo

	catMu   sync.RWMutex
	cats    []Category
	catMap  map[string]*Category
	catTime time.Time

	setMu    sync.RWMutex
	settings map[string]settingVal
	setTime  time.Time

	risk      riskCache     // sensitive words and IP bans
	indexKick chan struct{} // wakes the full-text indexer
	started   time.Time
}

type settingVal struct {
	Value   string
	Updated time.Time
}

func New(cfg *config.Config, db *pgxpool.Pool, rdb *redis.Client, md *markdown.Renderer, templates fs.FS) (*App, error) {
	a := &App{cfg: cfg, db: db, rdb: rdb, md: md, embeddedTemplates: templates, indexKick: make(chan struct{}, 1), started: time.Now()}
	warp, err := newWarp(cfg.WarpProxy)
	if err != nil {
		return nil, err
	}
	a.warp = warp
	a.ns = &http.Client{Transport: warp.transport, Timeout: 25 * time.Second, CheckRedirect: noRedirect}
	if err := a.initTemplates(); err != nil {
		return nil, err
	}
	a.site = &SiteInfo{
		Name: cfg.SiteName, Host: cfg.SiteHost, Twitter: cfg.Twitter,
		HeadExtra: template.HTML(cfg.HeadExtra), BodyExtra: template.HTML(cfg.BodyExtra),
		RSSURL: cfg.RSSURL, ProviderRulePost: cfg.ProviderRulePost, PremiumPost: cfg.PremiumPost, AdPost: cfg.AdPost,
		TelegramChannel: cfg.TelegramChannel, TelegramGroup: cfg.TelegramGroup,
		TelegramContact: cfg.TelegramContact, TelegramHandle: cfg.TelegramHandle,
		ContactEmail: cfg.ContactEmail, CopyrightStart: cfg.CopyrightStart,
		UISwitch: cfg.UISwitch,
	}
	if cfg.FriendSiteURL != "" && cfg.FriendSiteName != "" {
		a.site.FriendSite = &FriendSite{URL: cfg.FriendSiteURL, Name: cfg.FriendSiteName, Short: cfg.FriendSiteShort}
	}
	return a, nil
}

func (a *App) Handler() http.Handler {
	r := chi.NewRouter()
	r.Use(middleware.RealIP)
	r.Use(a.recoverer)
	r.Use(a.ipBanMiddleware)
	r.Use(a.sessionMiddleware)

	// static files
	pub := http.Dir(a.cfg.PublicDir)
	static := http.FileServer(pub)
	cacheStatic := func(h http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Cache-Control", "public, max-age=2592000")
			h.ServeHTTP(w, r)
		})
	}
	r.Handle("/static/*", cacheStatic(static))
	r.Get("/sw.js", a.serviceWorker)
	r.Get("/jump", a.pageJump)
	r.Get("/favicon.ico", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "public, max-age=2592000")
		http.ServeFile(w, r, filepath.Join(a.cfg.PublicDir, "static", "image", "brand", "icon-32.png"))
	})
	r.Get("/switch-ui", a.switchUI)
	r.Get("/robots.txt", a.robots)
	r.Get("/sitemap.xml", a.sitemap)
	r.Get("/rss.xml", a.rss)
	r.Get("/avatar/{file}", a.avatar)
	r.Get("/systemstyle/append.css", a.appendCSS)
	r.Get("/userstyle/{file}", a.userStyle)
	r.Get("/edge-cgi/ad/*", func(w http.ResponseWriter, r *http.Request) { writeJSON(w, ok(nil)) })

	// pages
	r.Get("/", a.pageHome)
	r.Get("/page-{n}", a.pageHome)
	r.Get("/categories/{cat}", a.pageCategory)
	r.Get("/categories/{cat}/page-{n}", a.pageCategory)
	r.Get("/award", a.pageAward)
	r.Get("/award/page-{n}", a.pageAward)
	r.Get("/search", a.pageSearch)
	r.Get("/post-{id}-{page}", a.pagePost)
	r.Get("/new-discussion", a.pageNewDiscussion)
	r.Get("/space/{uid}", a.pageSpace)
	a.legacyRoutes(r)
	r.Get("/notification", a.pageSimple("notification", "通知中心", false))
	r.Get("/ruling", a.pageSimple("ruling", "管理记录", false))
	r.Get("/board", a.pageSimple("board", "每日签到", false))
	r.Get("/fans", a.pageSimple("fans", "关注与粉丝", false))
	r.Get("/member", a.pageMember)
	r.Get("/progress", a.pageSimple("progress", "今日进度", true))
	r.Get("/credit", a.pageSimple("credit", "鸡腿账簿", true))
	r.Get("/stardust/list", a.pageSimple("stardust-list", "星辰账簿", true))
	r.Get("/stardust/payment", a.pageStardustPayment)
	r.Get("/stardust-payment", a.pageStardustPayment)
	r.Get("/signIn.html", a.pageSimple("signIn", "登录", true))
	r.Get("/emailSignIn.html", a.pageSimple("emailSignIn", "邮箱登录", true))
	r.Get("/smsSignIn.html", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/emailSignIn.html", http.StatusFound)
	})
	r.Get("/invite", a.pageSimple("invite", "邀请好友", true))
	r.Get("/register.html", a.pageSimple("register", "注册", false))
	r.Get("/setting", a.pageSimple("setting", "设置中心", false))
	r.Get("/friends", a.pageFriends)
	r.Get("/providers", a.pageProviders)
	r.Get("/lucky", a.pageLucky)
	r.Get("/about", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/post-"+itoa(a.cfg.AboutPost)+"-1", http.StatusFound)
	})
	r.Get("/termsofservice", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/post-"+itoa(a.cfg.TermsPost)+"-1", http.StatusFound)
	})
	r.Get("/control", a.pageControl)

	r.Route("/api", a.apiRoutes)

	r.NotFound(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/") {
			writeJSONStatus(w, 404, fail("Not Found"))
			return
		}
		a.notFound(w, r)
	})
	r.MethodNotAllowed(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/") {
			writeJSONStatus(w, 404, fail("Not Found"))
			return
		}
		a.notFound(w, r)
	})
	return r
}

func (a *App) apiRoutes(r chi.Router) {
	r.Use(a.originCheck)
	// account
	r.Post("/account/nodeseek/{uid}/prepare", a.nsPrepare)
	r.Post("/account/nodeseek/{uid}/claim", a.nsClaim)
	r.Post("/account/signIn", a.apiSignIn)
	r.Post("/account/emailSignIn", a.apiEmailSignIn)
	r.Post("/account/register", a.apiRegister)
	r.Post("/account/signOut", a.apiSignOut)
	r.Get("/account/signOut", a.apiSignOut)
	r.Post("/email", a.apiEmail)
	r.Get("/account/getInfo/{uid}", a.apiGetInfo)
	r.Get("/account/find/{q}", a.apiFind)
	r.Post("/account/introduction", a.auth(a.apiIntroduction))
	r.Get("/account/signIn-history", a.auth(a.apiSignInHistory))
	r.Post("/account/changePassword", a.auth(a.apiChangePassword))
	r.Post("/account/changePasswordByEmail", a.auth(a.apiChangePasswordByEmail))
	r.Post("/account/changePasswordBySms", a.auth(a.apiSmsUnavailable))
	r.Post("/account/changePhone", a.auth(a.apiSmsUnavailable))
	r.Get("/account/otp-status", a.auth(a.apiOtpStatus))
	r.Post("/account/otp", a.auth(a.apiOtp))
	r.Post("/account/changeEmail", a.auth(a.apiChangeEmail))
	r.Get("/account/telegram", a.auth(a.apiTelegramInfo))
	r.Post("/account/bind-telegram", a.auth(a.apiBindTelegram))
	r.Post("/account/unbind-telegram", a.auth(a.apiUnbindTelegram))
	r.Get("/telegram/botid", a.apiTelegramBotID)
	r.Get("/account/credit/page-{page}", a.auth(a.apiCredit))
	r.Post("/avatar/upload", a.auth(a.apiAvatarUpload))

	// invite
	r.Get("/invite/necessary", a.apiInviteNecessary)
	r.Get("/invite/config", a.apiInviteConfig)
	r.Get("/invite/list", a.auth(a.apiInviteList))
	r.Post("/invite/buyOne", a.auth(a.apiInviteBuy))

	// fans
	r.Post("/fans/add", a.auth(a.apiFansAdd))
	r.Post("/fans/del", a.auth(a.apiFansDel))
	r.Get("/fans/{type}", a.auth(a.apiFansList))

	// content
	r.Post("/next/preview", a.auth(a.apiPreview))
	r.Get("/next/stickers", a.apiStickers)
	r.Post("/next/otp/begin", a.auth(a.apiOtpBegin))
	r.Post("/next/otp/confirm", a.auth(a.apiOtpConfirm))
	r.Post("/content/new-discussion", a.auth(a.apiNewDiscussion))
	r.Post("/content/new-comment", a.auth(a.apiNewComment))
	r.Post("/content/edit-discussion", a.auth(a.apiEditDiscussion))
	r.Post("/content/edit-comment", a.auth(a.apiEditComment))
	r.Post("/content/pin-comment", a.auth(a.apiPinComment))
	r.Post("/content/report", a.auth(a.apiReport))
	r.Get("/content/report-reasons", a.apiReportReasons)
	r.Post("/content/list-categories", func(w http.ResponseWriter, r *http.Request) { writeJSON(w, ok(nil)) })
	r.Get("/content/list-categories", a.apiListCategories)
	r.Get("/content/list-discussions", a.apiListDiscussions)
	r.Get("/content/list-comments", a.apiListComments)
	r.Get("/content/floor-data", a.apiFloorData)
	r.Post("/content/{mode}", func(w http.ResponseWriter, r *http.Request) { writeJSON(w, fail("未知操作")) })

	// statistics
	r.Post("/statistics/like", a.auth(a.apiReaction("like")))
	r.Post("/statistics/dislike", a.auth(a.apiReaction("dislike")))
	r.Post("/statistics/upvote", a.auth(a.apiReaction("upvote")))
	r.Post("/statistics/collection", a.auth(a.apiCollection))
	r.Get("/statistics/list-collection", a.auth(a.apiListCollection))

	// progress / attendance
	r.Get("/progress/today", a.auth(a.apiProgressToday))
	r.Get("/attendance/board", a.apiAttendanceBoard)
	r.Post("/attendance", a.auth(a.apiAttendance))

	// notifications
	r.Get("/notification/unread-count", a.auth(a.apiUnreadCount))
	r.Get("/notification/reply-to-me/list", a.auth(a.apiNotifyList("reply")))
	r.Get("/notification/at-me/list", a.auth(a.apiNotifyList("atme")))
	r.Post("/notification/reply-to-me/markViewed", a.auth(a.apiNotifyMark("reply", "replys")))
	r.Post("/notification/at-me/markViewed", a.auth(a.apiNotifyMark("atme", "atMe")))
	r.Post("/notification/reply-to-me/markViewedComments", a.auth(a.apiMarkViewedComments))
	r.Get("/notification/message/list", a.auth(a.apiMessageList))
	r.Get("/notification/message/with/{uid}", a.auth(a.apiMessageWith))
	r.Post("/notification/message/send", a.auth(a.apiMessageSend))
	r.Post("/notification/message/markViewed", a.auth(a.apiMessageMark))

	// settings
	r.Get("/block-list/list", a.auth(a.apiBlockList))
	r.Post("/block-list/add", a.auth(a.apiBlockAdd))
	r.Post("/block-list/del", a.auth(a.apiBlockDel))
	r.Post("/preference/list", a.auth(a.apiPrefList))
	r.Post("/preference/set", a.auth(a.apiPrefSet))
	r.Get("/style", a.auth(a.apiStyleGet))
	r.Post("/style", a.auth(a.apiStyleSet))
	r.Get("/homepage", a.auth(a.apiHomepageGet))
	r.Post("/homepage", a.auth(a.apiHomepageSet))

	// stardust
	r.Get("/stardust/list", a.apiStardustList)
	r.Post("/stardust/payment-prepare", a.signed(a.auth(a.apiStardustPrepare)))
	r.Post("/stardust/send", a.signed(a.auth(a.apiStardustSend)))

	// vote
	r.Post("/vote/info", a.signed(a.auth(a.apiVoteCreate)))
	r.Get("/vote/info/{id}", a.signed(a.apiVoteGet))
	r.Delete("/vote/info/{id}", a.signed(a.auth(a.apiVoteDelete)))
	r.Post("/vote/voteforitem", a.signed(a.auth(a.apiVoteFor)))
	r.Post("/vote/lock/{id}", a.signed(a.auth(a.apiVoteLock)))
	r.Get("/vote/voter-of-item", a.signed(a.apiVoterOfItem))

	// misc
	r.Get("/promotion/list", a.signed(a.apiPromotionList))
	r.Get("/admin/ruling/page-{page}", a.auth(a.apiRulingPage))
	r.Get("/admin/ruling/id-{id}", a.auth(a.apiRulingID))
	r.Post("/admin/manage", a.admin(a.apiAdminManage))
	r.Get("/admin/target", a.admin(a.apiAdminTarget))
	r.Route("/admin/control", a.controlRoutes)
}

func (a *App) recoverer(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if rec := recover(); rec != nil {
				if rec == http.ErrAbortHandler {
					panic(rec)
				}
				log.Printf("panic %s %s: %v\n%s", r.Method, r.URL.Path, rec, middleware.GetReqID(r.Context()))
				if strings.HasPrefix(r.URL.Path, "/api/") {
					writeJSONStatus(w, 500, fail("服务器内部错误"))
				} else {
					http.Error(w, "Internal Server Error", 500)
				}
			}
		}()
		next.ServeHTTP(w, r)
	})
}

type noticeView struct {
	Heading, Message string
	SignIn           bool
}

// notice renders a short message page (404, 403, ...).
func (a *App) notice(w http.ResponseWriter, r *http.Request, status int, n noticeView) {
	p := a.newPage(r, "notice", n.Heading)
	p.NoIndex = true
	p.Data = &n
	a.render(w, r, "notice", p, status)
}

func (a *App) notFound(w http.ResponseWriter, r *http.Request) {
	a.notice(w, r, http.StatusNotFound, noticeView{Heading: "页面不存在", Message: "你访问的页面不存在，或者已经被删除。"})
}

// StartJobs launches background maintenance (view-count flush).
func (a *App) StartJobs(ctx context.Context) {
	if a.warp.socks == nil {
		log.Print("WARP_PROXY missing: external services and NodeSeek sync disabled")
	} else if a.cfg.NodeSeekSync {
		go a.runNodeSeek(ctx)
	}
	go a.runIndexer(ctx)
	a.requeueReports(ctx)
	for i := 0; i < 2; i++ {
		go a.runModerationWorker(ctx)
	}
	go func() {
		t := time.NewTicker(30 * time.Second)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				a.flushViews(context.Background())
				return
			case <-t.C:
				a.flushViews(ctx)
			}
		}
	}()
}
