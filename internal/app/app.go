// Package app implements the NodeSeek-compatible web application.
package app

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"html/template"
	"io/fs"
	"log"
	"net/http"
	"os"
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
	tplNext           map[string]*template.Template // nil when the next UI is not built
	nextAssets        *nextAssets
	site              *SiteInfo

	catMu   sync.RWMutex
	cats    []Category
	catMap  map[string]*Category
	catTime time.Time

	setMu    sync.RWMutex
	settings map[string]settingVal
	setTime  time.Time

	patchedAssets map[string][]byte // /assets/<name> served from memory, see prepareTurnstileAsset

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
	tpl, err := loadTemplates(a.templateFS())
	if err != nil {
		return nil, err
	}
	a.tpl = tpl
	a.initNext()
	a.site = &SiteInfo{
		Name: cfg.SiteName, Host: cfg.SiteHost, Twitter: cfg.Twitter,
		HeadExtra: template.HTML(cfg.HeadExtra), BodyExtra: template.HTML(cfg.BodyExtra),
		RSSURL: cfg.RSSURL, ProviderRulePost: cfg.ProviderRulePost, PremiumPost: cfg.PremiumPost, AdPost: cfg.AdPost,
		TelegramChannel: cfg.TelegramChannel, TelegramGroup: cfg.TelegramGroup,
		TelegramContact: cfg.TelegramContact, TelegramHandle: cfg.TelegramHandle,
		ContactEmail: cfg.ContactEmail, CopyrightStart: cfg.CopyrightStart,
	}
	if cfg.FriendSiteURL != "" && cfg.FriendSiteName != "" {
		a.site.FriendSite = &FriendSite{URL: cfg.FriendSiteURL, Name: cfg.FriendSiteName, Short: cfg.FriendSiteShort}
	}
	a.prepareTurnstileAsset()
	return a, nil
}

// turnstileChain lists the bundles between the page and the Turnstile widget,
// dependencies first: postLogin holds the widget, the index-* chunks import
// it (and index-Bz3 is imported by three others), loader imports them all and
// is referenced by layout.tmpl.
var turnstileChain = []string{
	"postLogin-DGapbrdl.js",
	"index-Bz3_0Bch.js", "index-Ch-FrRLP.js",
	"index-WNVpTr5o.js", "index-BKp36xgc.js", "index-BVOe8wF1.js",
	"loader-S853PTlX.js",
}

// prepareTurnstileAsset rewrites the Turnstile widget inside the postLogin
// bundle, which every captcha form (sign-in, register, email code) imports.
// The original bundles hard-code nodeseek.com's sitekeys, which Cloudflare
// rejects on any other hostname. With TURNSTILE_SITEKEY set the widget uses
// that key; without it the widget skips Cloudflare entirely and reports a
// placeholder token at once, which verifyTurnstile accepts when no secret is
// configured.
//
// The patched widget and every bundle on its import chain are then served
// under content-hashed names (loader-S853PTlX.<hash>.js, ...), so a change
// reaches visitors at once instead of waiting for Cloudflare's and the
// browsers' caches of the original names to expire. The original names keep
// working and serve the patched content too.
func (a *App) prepareTurnstileAsset() {
	a.site.LoaderJS = "/assets/" + turnstileChain[len(turnstileChain)-1]
	dir := filepath.Join(a.cfg.PublicDir, "assets")
	b, err := os.ReadFile(filepath.Join(dir, turnstileChain[0]))
	if err != nil {
		return
	}
	s := string(b)
	var from, to string
	if a.cfg.TurnstileSiteKey != "" {
		key, _ := json.Marshal(a.cfg.TurnstileSiteKey)
		from, to = `sitekey:e.siteKey`, `sitekey:`+string(key)
	} else {
		from = `w(async()=>{try{await p(),f()}catch(t){n("error",t)}})`
		to = `w(()=>{n("success","disabled"),n("update:modelValue","disabled")})`
	}
	if strings.Count(s, from) != 1 {
		log.Printf("turnstile: postLogin bundle changed, captcha widget left as is")
		return
	}
	out := map[string][]byte{}
	renames := []string{}
	for i, name := range turnstileChain {
		if i > 0 {
			b, err := os.ReadFile(filepath.Join(dir, name))
			if err != nil {
				log.Printf("turnstile: %v", err)
				return
			}
			s = strings.NewReplacer(renames...).Replace(string(b))
		} else {
			s = strings.Replace(s, from, to, 1)
		}
		sum := sha256.Sum256([]byte(s))
		hashed := strings.TrimSuffix(name, ".js") + "." + hex.EncodeToString(sum[:4]) + ".js"
		out[name], out[hashed] = []byte(s), []byte(s)
		renames = append(renames, name, hashed)
	}
	a.patchedAssets = out
	a.site.LoaderJS = "/assets/" + renames[len(renames)-1]
}

func (a *App) Handler() http.Handler {
	r := chi.NewRouter()
	r.Use(middleware.RealIP)
	r.Use(a.recoverer)
	r.Use(a.ipBanMiddleware)
	r.Use(a.sessionMiddleware)
	r.Use(a.uiToggle)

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
	r.Get("/assets/{name}", func(w http.ResponseWriter, r *http.Request) {
		name := chi.URLParam(r, "name")
		if body, ok := a.patchedAssets[name]; ok {
			w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
			if strings.Count(name, ".") > 1 { // content-hashed name
				w.Header().Set("Cache-Control", "public, max-age=2592000, immutable")
			} else {
				w.Header().Set("Cache-Control", "no-cache")
			}
			w.Write(body)
			return
		}
		cacheStatic(static).ServeHTTP(w, r)
	})
	r.Handle("/assets/*", cacheStatic(static))
	r.Get("/sw.js", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		http.ServeFile(w, r, filepath.Join(a.cfg.PublicDir, "sw.js"))
	})
	r.Get("/jump", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		http.ServeFile(w, r, filepath.Join(a.cfg.PublicDir, "jump.html"))
	})
	r.Get("/favicon.ico", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "public, max-age=2592000")
		http.ServeFile(w, r, filepath.Join(a.cfg.PublicDir, "static", "image", "brand", "icon-32.png"))
	})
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
	r.Get("/notification", a.pageMounted("notification", "NodeSeek-通知中心", "notification-mount", "notification.12b48cfc3f5f38b8fc9d.js", 2, true, false))
	r.Get("/ruling", a.pageMounted("ruling", "NodeSeek-管理记录", "ruling-mount", "ruling.79933788162a40da9798.js", 3, true, false))
	r.Get("/board", a.pageMounted("board", "NodeSeek", "board-mount", "board.1835d95b7fab7c7d4d3c.js", 6, false, false))
	r.Get("/fans", a.pageMounted("fans", "NodeSeek", "fans-mount", "fans.066db023d529d50dae86.js", 5, true, false))
	r.Get("/member", a.pageMember)
	r.Get("/progress", a.pageLeftMounted("progress", "NodeSeek-进度", "progress-mount", "progress.4acf94bb89b94a43b2eb.js", 4))
	r.Get("/credit", a.pageLeftMounted("credit", "NodeSeek-账簿", "credit-mount", "credit.55c6356fb42265f63a63.js", 2))
	r.Get("/stardust/list", a.pageLeftMounted("stardust-list", "NodeSeek-星辰账簿", "stardust-list-mount", "stardustList.3b664b2c66ef0c637662.js", 3))
	r.Get("/stardust/payment", a.pageStardustPayment)
	r.Get("/stardust-payment", a.pageStardustPayment)
	r.Get("/signIn.html", a.pageAuthLeft("signIn", "NodeSeek-登录"))
	r.Get("/emailSignIn.html", a.pageAuthLeft("emailSignIn", "NodeSeek"))
	r.Get("/smsSignIn.html", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/emailSignIn.html", http.StatusFound)
	})
	r.Get("/invite", a.pageAuthLeft("invite", "NodeSeek-邀请好友"))
	r.Get("/register.html", a.pageFrame("register", "NodeSeek-注册", false))
	r.Get("/setting", a.pageFrame("setting", "NodeSeek-设置中心", true))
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
		expressNotFound(w, r)
	})
	r.MethodNotAllowed(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/") {
			writeJSONStatus(w, 404, fail("Not Found"))
			return
		}
		expressNotFound(w, r)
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
	r.Post("/next/preview", a.auth(a.apiNextPreview))
	r.Get("/next/stickers", a.apiNextStickers)
	r.Post("/next/otp/begin", a.auth(a.apiNextOtpBegin))
	r.Post("/next/otp/confirm", a.auth(a.apiNextOtpConfirm))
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

// expressNotFound mimics the Express default 404 page.
func expressNotFound(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(404)
	w.Write([]byte("<!DOCTYPE html>\n<html lang=\"en\">\n<head>\n<meta charset=\"utf-8\">\n<title>Error</title>\n</head>\n<body>\n<pre>Cannot GET " + template.HTMLEscapeString(r.URL.Path) + "</pre>\n</body>\n</html>\n"))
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
