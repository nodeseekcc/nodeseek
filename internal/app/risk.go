package app

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log"
	"net"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"
)

// ---- configuration ---------------------------------------------------------

// RiskConfig is stored as JSON in site_settings under "risk".
type RiskConfig struct {
	// New accounts (younger than NewUserHours).
	NewUserHours        int  `json:"new_user_hours"`         // 0 disables new-account rules
	NewUserWaitMinutes  int  `json:"new_user_wait_minutes"`  // cannot post at all right after registering
	NewUserReview       bool `json:"new_user_review"`        // content goes to the review queue
	NewUserPostsPerDay  int  `json:"new_user_posts_per_day"` // 0 = unlimited
	NewUserCommentsHour int  `json:"new_user_comments_hour"` // 0 = unlimited

	// Level based rules.
	ReviewBelowLevel int `json:"review_below_level"` // content of users below this level is reviewed (0 = off)
	LinkLevel        int `json:"link_level"`         // users below this level ...
	MaxLinks         int `json:"max_links"`          // ... may post at most this many links before review

	// Everyone.
	PostIntervalSec    int `json:"post_interval_sec"`    // minimum seconds between posts
	CommentIntervalSec int `json:"comment_interval_sec"` // minimum seconds between comments
	PostsPerDay        int `json:"posts_per_day"`        // 0 = unlimited
	DuplicateMinutes   int `json:"duplicate_minutes"`    // identical content by the same user within N minutes is refused

	// Registration and login.
	RegisterPerIPDay  int      `json:"register_per_ip_day"`  // 0 = unlimited
	EmailDomainMode   string   `json:"email_domain_mode"`    // off | blacklist | whitelist
	EmailDomains      []string `json:"email_domains"`        // e.g. ["mailinator.com"]
	LoginFailPerIP15m int      `json:"login_fail_per_ip_15m"` // 0 = unlimited

	// User reports.
	ReportMinLevel      int `json:"report_min_level"`      // users below this level cannot report (0 = off)
	ReportPerDay        int `json:"report_per_day"`        // reports per user per day (0 = unlimited)
	ReportHideThreshold int `json:"report_hide_threshold"` // hide content once this many users reported it (0 = off)
}

func defaultRiskConfig() RiskConfig {
	return RiskConfig{
		NewUserHours: 24, NewUserWaitMinutes: 0, NewUserReview: false, NewUserPostsPerDay: 3, NewUserCommentsHour: 30,
		ReviewBelowLevel: 0, LinkLevel: 1, MaxLinks: 3,
		PostIntervalSec: 30, CommentIntervalSec: 5, PostsPerDay: 0, DuplicateMinutes: 10,
		RegisterPerIPDay: 5, EmailDomainMode: "off", EmailDomains: []string{}, LoginFailPerIP15m: 20,
		ReportMinLevel: 0, ReportPerDay: 20, ReportHideThreshold: 5,
	}
}

func (a *App) riskConfig(ctx context.Context) RiskConfig {
	c := defaultRiskConfig()
	if s := a.setting(ctx, "risk"); s != "" {
		json.Unmarshal([]byte(s), &c)
	}
	if c.EmailDomains == nil {
		c.EmailDomains = []string{}
	}
	return c
}

// ---- events ----------------------------------------------------------------

type riskEvent struct {
	Kind, Action string
	MemberID     int64
	IP           string
	TargetType   string
	TargetID     int64
	Detail       string
}

func (a *App) logRisk(ctx context.Context, e riskEvent) {
	var mid, tid any
	if e.MemberID > 0 {
		mid = e.MemberID
	}
	if e.TargetID > 0 {
		tid = e.TargetID
	}
	if _, err := a.db.Exec(context.WithoutCancel(ctx), `INSERT INTO risk_events (kind, action, member_id, ip, target_type, target_id, detail)
		VALUES ($1,$2,$3,NULLIF($4,''),NULLIF($5,''),$6,$7)`, e.Kind, e.Action, mid, e.IP, e.TargetType, tid, truncRunes(e.Detail, 500)); err != nil {
		log.Printf("risk event: %v", err)
	}
}

// ---- sensitive words and IP bans (cached) ---------------------------------

type sensitiveWord struct {
	ID          int64
	Word        string // lower-cased
	Action      string
	Replacement string
}

type ipBan struct {
	net   *net.IPNet
	scope string
}

type riskCache struct {
	mu     sync.RWMutex
	words  []sensitiveWord
	bans   []ipBan
	loaded time.Time
}

func (a *App) invalidateRisk() {
	a.risk.mu.Lock()
	a.risk.loaded = time.Time{}
	a.risk.mu.Unlock()
}

func (a *App) riskData(ctx context.Context) ([]sensitiveWord, []ipBan) {
	a.risk.mu.RLock()
	fresh := time.Since(a.risk.loaded) < cacheTTL
	words, bans := a.risk.words, a.risk.bans
	a.risk.mu.RUnlock()
	if fresh {
		return words, bans
	}
	words, bans = nil, nil
	rows, err := a.db.Query(ctx, `SELECT id, lower(word), action, replacement FROM sensitive_words ORDER BY length(word) DESC`)
	if err == nil {
		for rows.Next() {
			var w sensitiveWord
			if rows.Scan(&w.ID, &w.Word, &w.Action, &w.Replacement) == nil && w.Word != "" {
				words = append(words, w)
			}
		}
		rows.Close()
	}
	rows, err = a.db.Query(ctx, `SELECT cidr::text, scope FROM ip_bans WHERE expires_at IS NULL OR expires_at > now()`)
	if err == nil {
		for rows.Next() {
			var c, scope string
			if rows.Scan(&c, &scope) == nil {
				if _, n, err := net.ParseCIDR(c); err == nil {
					bans = append(bans, ipBan{n, scope})
				}
			}
		}
		rows.Close()
	}
	a.risk.mu.Lock()
	a.risk.words, a.risk.bans, a.risk.loaded = words, bans, time.Now()
	a.risk.mu.Unlock()
	return words, bans
}

// ipBanned reports whether ip is banned for the given scope ("write" bans
// apply to writes only, "all" bans to everything).
func (a *App) ipBanned(ctx context.Context, ip string, writing bool) bool {
	addr := net.ParseIP(ip)
	if addr == nil {
		return false
	}
	_, bans := a.riskData(ctx)
	for _, b := range bans {
		if (b.scope == "all" || writing) && b.net.Contains(addr) {
			return true
		}
	}
	return false
}

// ipBanMiddleware rejects every request from addresses with an "all" ban.
func (a *App) ipBanMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if a.ipBanned(r.Context(), clientIP(r), false) {
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			w.WriteHeader(http.StatusForbidden)
			w.Write([]byte("Forbidden"))
			return
		}
		next.ServeHTTP(w, r)
	})
}

// ---- checks ----------------------------------------------------------------

// riskDecision is the outcome of checking a piece of content.
type riskDecision struct {
	Block   string   // non-empty: refuse with this message
	Review  []string // non-empty: store as pending with these reasons
	Content string   // content after replacements
	events  []riskEvent // non-blocking events, logged once the content has an id
}

// logEvents records the deferred events of a decision against the stored content.
func (a *App) logEvents(ctx context.Context, d riskDecision, targetID int64) {
	for _, e := range d.events {
		e.TargetID = targetID
		a.logRisk(ctx, e)
	}
}

var linkRe = regexp.MustCompile(`(?i)https?://`)

// checkContent runs the content rules for a new post (title != "") or comment.
// It also performs rate limiting, so call it once per submission.
func (a *App) checkContent(ctx context.Context, me *Member, ip, kind, title, content string) riskDecision {
	cfg := a.riskConfig(ctx)
	d := riskDecision{Content: content}
	ev := func(k, action, detail string) {
		e := riskEvent{Kind: k, Action: action, MemberID: me.ID, IP: ip, TargetType: kind, Detail: detail}
		if action == "block" {
			a.logRisk(ctx, e) // refused: there is no content to point at
		} else {
			d.events = append(d.events, e)
		}
	}
	if me.Admin() {
		return d
	}
	if a.ipBanned(ctx, ip, true) {
		ev("ip_ban", "block", "")
		d.Block = "你的网络环境存在风险，暂时无法发布内容"
		return d
	}

	age := time.Since(me.CreatedAt)
	isNew := cfg.NewUserHours > 0 && age < time.Duration(cfg.NewUserHours)*time.Hour
	if isNew && cfg.NewUserWaitMinutes > 0 && age < time.Duration(cfg.NewUserWaitMinutes)*time.Minute {
		ev("new_account", "block", "注册后等待期内发布")
		d.Block = fmt.Sprintf("新注册用户需等待 %d 分钟后才能发布内容", cfg.NewUserWaitMinutes)
		return d
	}

	// sensitive words
	if w := a.checkWords(ctx, me, ip, kind, title, content); w.Block != "" {
		return w
	} else {
		d.Content = w.Content
		d.Review = append(d.Review, w.Review...)
		d.events = append(d.events, w.events...)
	}

	// duplicates (checked here, recorded once everything else passed)
	uid := itoa(me.ID)
	dupKey := ""
	if cfg.DuplicateMinutes > 0 {
		sum := sha256.Sum256([]byte(strings.TrimSpace(title) + "\x00" + strings.Join(strings.Fields(content), " ")))
		dupKey = "dup:" + uid + ":" + hex.EncodeToString(sum[:12])
		if n, err := a.rdb.Exists(ctx, dupKey).Result(); err == nil && n > 0 {
			ev("duplicate", "block", truncRunes(title+" "+content, 80))
			d.Block = "请勿重复发布相同的内容"
			return d
		}
	}

	// frequency (consumes quota, so it runs after the refusals above)
	if kind == "post" {
		if cfg.PostIntervalSec > 0 && !a.rateLimit(ctx, "newpost:"+uid, 1, time.Duration(cfg.PostIntervalSec)*time.Second) {
			d.Block = "发帖过于频繁，请稍后再试"
			return d
		}
		limit := cfg.PostsPerDay
		if isNew && cfg.NewUserPostsPerDay > 0 && (limit == 0 || cfg.NewUserPostsPerDay < limit) {
			limit = cfg.NewUserPostsPerDay
		}
		if limit > 0 && !a.rateLimit(ctx, "postday:"+uid, int64(limit), 24*time.Hour) {
			ev("rate_limit", "block", fmt.Sprintf("每日发帖上限 %d", limit))
			d.Block = fmt.Sprintf("今日发帖已达上限（%d）", limit)
			return d
		}
	} else {
		if cfg.CommentIntervalSec > 0 && !a.rateLimit(ctx, "comment:"+uid, 1, time.Duration(cfg.CommentIntervalSec)*time.Second) {
			d.Block = "评论过于频繁，请稍后再试"
			return d
		}
		if isNew && cfg.NewUserCommentsHour > 0 && !a.rateLimit(ctx, "commenthour:"+uid, int64(cfg.NewUserCommentsHour), time.Hour) {
			ev("rate_limit", "block", fmt.Sprintf("新用户每小时评论上限 %d", cfg.NewUserCommentsHour))
			d.Block = "评论过于频繁，请稍后再试"
			return d
		}
	}

	if dupKey != "" {
		a.rdb.Set(ctx, dupKey, 1, time.Duration(cfg.DuplicateMinutes)*time.Minute)
	}

	// links
	if cfg.LinkLevel > 0 && me.Rank() < cfg.LinkLevel {
		if n := len(linkRe.FindAllStringIndex(content, -1)); n > cfg.MaxLinks {
			d.Review = append(d.Review, fmt.Sprintf("低等级用户发布了 %d 个链接", n))
			ev("link_limit", "review", fmt.Sprintf("%d links", n))
		}
	}
	if isNew && cfg.NewUserReview {
		d.Review = append(d.Review, "新注册用户内容需审核")
		ev("new_account", "review", "")
	}
	if cfg.ReviewBelowLevel > 0 && me.Rank() < cfg.ReviewBelowLevel {
		d.Review = append(d.Review, fmt.Sprintf("等级低于 Lv%d 的用户内容需审核", cfg.ReviewBelowLevel))
		ev("low_level", "review", "")
	}
	return d
}

// replaceFold replaces every case-insensitive occurrence of word (lower-case).
func replaceFold(s, word, repl string) string {
	re, err := regexp.Compile("(?i)" + regexp.QuoteMeta(word))
	if err != nil {
		return s
	}
	return re.ReplaceAllLiteralString(s, repl)
}

// checkRegister applies registration rules. It returns a user-facing error message or "".
func (a *App) checkRegister(ctx context.Context, ip, email string) string {
	cfg := a.riskConfig(ctx)
	ev := func(k, detail string) {
		a.logRisk(ctx, riskEvent{Kind: k, Action: "block", IP: ip, TargetType: "register", Detail: detail})
	}
	if a.ipBanned(ctx, ip, true) {
		ev("ip_ban", email)
		return "你的网络环境存在风险，暂时无法注册"
	}
	if cfg.EmailDomainMode == "blacklist" || cfg.EmailDomainMode == "whitelist" {
		domain := ""
		if i := strings.LastIndex(email, "@"); i >= 0 {
			domain = strings.ToLower(email[i+1:])
		}
		listed := false
		for _, d := range cfg.EmailDomains {
			d = strings.ToLower(strings.TrimSpace(d))
			if d != "" && (domain == d || strings.HasSuffix(domain, "."+d)) {
				listed = true
				break
			}
		}
		if (cfg.EmailDomainMode == "blacklist" && listed) || (cfg.EmailDomainMode == "whitelist" && !listed) {
			ev("email_domain", email)
			return "不支持使用该邮箱域名注册"
		}
	}
	if cfg.RegisterPerIPDay > 0 {
		var n int
		a.db.QueryRow(ctx, `SELECT count(*) FROM members WHERE register_ip=$1 AND created_at > now()-interval '1 day'`, ip).Scan(&n)
		if n >= cfg.RegisterPerIPDay {
			ev("register_limit", email)
			return "该网络今日注册次数过多，请明天再试"
		}
	}
	return ""
}

// checkLogin enforces IP bans and the failed-login budget. failed must be
// called after a wrong password.
func (a *App) checkLogin(ctx context.Context, ip string) string {
	if a.ipBanned(ctx, ip, true) {
		a.logRisk(ctx, riskEvent{Kind: "ip_ban", Action: "block", IP: ip, TargetType: "login"})
		return "你的网络环境存在风险，暂时无法登录"
	}
	cfg := a.riskConfig(ctx)
	if cfg.LoginFailPerIP15m > 0 {
		n, _ := a.rdb.Get(ctx, "loginfail:"+ip).Int()
		if n >= cfg.LoginFailPerIP15m {
			return "登录失败次数过多，请 15 分钟后再试"
		}
	}
	return ""
}

func (a *App) loginFailed(ctx context.Context, ip, name string) {
	key := "loginfail:" + ip
	n, err := a.rdb.Incr(ctx, key).Result()
	if err == nil && n == 1 {
		a.rdb.Expire(ctx, key, 15*time.Minute)
	}
	cfg := a.riskConfig(ctx)
	if cfg.LoginFailPerIP15m > 0 && int(n) == cfg.LoginFailPerIP15m {
		a.logRisk(ctx, riskEvent{Kind: "rate_limit", Action: "block", IP: ip, TargetType: "login", Detail: "连续登录失败：" + name})
	}
}

// checkWords applies the sensitive-word list only (used for new content and edits).
func (a *App) checkWords(ctx context.Context, me *Member, ip, kind, title, content string) riskDecision {
	d := riskDecision{Content: content}
	if me.Admin() {
		return d
	}
	ev := func(k, action, detail string) {
		e := riskEvent{Kind: k, Action: action, MemberID: me.ID, IP: ip, TargetType: kind, Detail: detail}
		if action == "block" {
			a.logRisk(ctx, e) // refused: there is no content to point at
		} else {
			d.events = append(d.events, e)
		}
	}
	words, _ := a.riskData(ctx)
	lowTitle, lowContent := strings.ToLower(title), strings.ToLower(content)
	for _, w := range words {
		inTitle, inBody := strings.Contains(lowTitle, w.Word), strings.Contains(lowContent, w.Word)
		if !inTitle && !inBody {
			continue
		}
		a.db.Exec(ctx, `UPDATE sensitive_words SET hits=hits+1 WHERE id=$1`, w.ID)
		switch w.Action {
		case "block":
			ev("sensitive_word", "block", w.Word)
			d.Block = "内容包含违禁词，无法发布"
			return d
		case "replace":
			if inBody {
				d.Content = replaceFold(d.Content, w.Word, w.Replacement)
				lowContent = strings.ToLower(d.Content)
			}
			if inTitle {
				d.Review = append(d.Review, "标题包含敏感词：“"+w.Word+"”")
			}
			ev("sensitive_word", "replace", w.Word)
		default:
			d.Review = append(d.Review, "包含敏感词：“"+w.Word+"”")
			ev("sensitive_word", "review", w.Word)
		}
	}
	return d
}
