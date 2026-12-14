// Package config loads runtime configuration from environment variables.
package config

import (
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	WarpProxy        string
	NodeSeekSync     bool
	NodeSeekInterval time.Duration

	UISwitch       bool // show the switch between the rewritten and the classic frontend
	BackgroundJobs bool // false on the second container of a side-by-side setup

	Listen      string
	DatabaseURL string
	RedisAddr   string
	RedisPass   string
	RedisDB     int

	SiteURL         string // public base URL, e.g. https://www.example.com
	SiteName        string
	SiteDescription string
	SiteHost        string // derived from SiteURL

	CookieSecure bool
	SessionTTL   time.Duration

	// Cloudflare Turnstile. When TurnstileSecret is empty captcha tokens
	// are not verified (development mode).
	TurnstileSiteKey string
	TurnstileSecret  string

	// SMTP for verification codes. When SMTPHost is empty, codes are
	// written to the log instead (development mode).
	SMTPHost string
	SMTPPort int
	SMTPUser string
	SMTPPass string
	SMTPFrom string

	TelegramBotToken string
	TelegramBotID    string

	// Enforce the x-dynamic-sign header sent by the original "api client".
	VerifyDynamicSign bool

	// Optional HTML injected into <head> / end of <body> (analytics …).
	HeadExtra string
	BodyExtra string

	// Origins (besides SiteURL) allowed to request stardust payments.
	PaymentOrigins []string

	PublicDir   string // static assets directory
	TemplateDir string // optional: load templates from disk instead of the embedded copy

	// Footer / branding
	ContactEmail     string
	TelegramContact  string
	TelegramHandle   string
	TelegramChannel  string
	TelegramGroup    string
	RSSURL           string
	FriendSiteName   string
	FriendSiteShort  string
	FriendSiteURL    string
	Twitter          string
	CopyrightStart   int
	ProviderRulePost int64
	PremiumPost      int64
	AdPost           int64
	AboutPost        int64
	TermsPost        int64
}

func env(key, def string) string {
	if v, ok := os.LookupEnv(key); ok && v != "" {
		return v
	}
	return def
}

// envOpt is like env, but a variable that is set to an empty value stays
// empty (used for optional links whose defaults point at nodeseek.com).
func envOpt(key, def string) string {
	if v, ok := os.LookupEnv(key); ok {
		return v
	}
	return def
}

func envInt(key string, def int) int {
	if v := os.Getenv(key); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			return n
		}
	}
	return def
}

func envBool(key string, def bool) bool {
	if v := os.Getenv(key); v != "" {
		b, err := strconv.ParseBool(v)
		if err == nil {
			return b
		}
	}
	return def
}

func Load() *Config {
	c := &Config{
		WarpProxy:         strings.TrimSpace(os.Getenv("WARP_PROXY")),
		NodeSeekSync:      envBool("NODESEEK_SYNC", true),
		NodeSeekInterval:  time.Duration(max(60, envInt("NODESEEK_INTERVAL_SECONDS", 180))) * time.Second,
		UISwitch:          envBool("UI_SWITCH", false),
		BackgroundJobs:    envBool("BACKGROUND_JOBS", true),
		Listen:            env("LISTEN", ":8080"),
		DatabaseURL:       env("DATABASE_URL", "postgres://nodeseek:nodeseek@127.0.0.1:5432/nodeseek?sslmode=disable"),
		RedisAddr:         env("REDIS_ADDR", "127.0.0.1:6379"),
		RedisPass:         env("REDIS_PASSWORD", ""),
		RedisDB:           envInt("REDIS_DB", 0),
		SiteURL:           strings.TrimRight(env("SITE_URL", "http://localhost:8080"), "/"),
		SiteName:          env("SITE_NAME", "NodeSeek"),
		SiteDescription:   env("SITE_DESCRIPTION", ""),
		CookieSecure:      envBool("COOKIE_SECURE", false),
		SessionTTL:        time.Duration(envInt("SESSION_DAYS", 30)) * 24 * time.Hour,
		TurnstileSiteKey:  env("TURNSTILE_SITEKEY", ""),
		TurnstileSecret:   env("TURNSTILE_SECRET", ""),
		SMTPHost:          env("SMTP_HOST", ""),
		SMTPPort:          envInt("SMTP_PORT", 465),
		SMTPUser:          env("SMTP_USER", ""),
		SMTPPass:          env("SMTP_PASSWORD", ""),
		SMTPFrom:          env("SMTP_FROM", ""),
		TelegramBotToken:  env("TELEGRAM_BOT_TOKEN", ""),
		TelegramBotID:     env("TELEGRAM_BOT_ID", ""),
		VerifyDynamicSign: envBool("VERIFY_DYNAMIC_SIGN", false),
		HeadExtra:         env("HEAD_EXTRA", ""),
		BodyExtra:         env("BODY_EXTRA", ""),
		PublicDir:         env("PUBLIC_DIR", "web/public"),
		TemplateDir:       env("TEMPLATE_DIR", ""),
		ContactEmail:      env("CONTACT_EMAIL", ""),
		TelegramContact:   envOpt("TELEGRAM_CONTACT", ""),
		TelegramHandle:    envOpt("TELEGRAM_HANDLE", ""),
		TelegramChannel:   envOpt("TELEGRAM_CHANNEL", ""),
		TelegramGroup:     envOpt("TELEGRAM_GROUP", ""),
		RSSURL:            env("RSS_URL", "/rss.xml"),
		FriendSiteName:    envOpt("FRIEND_SITE_NAME", ""),
		FriendSiteShort:   envOpt("FRIEND_SITE_SHORT", ""),
		FriendSiteURL:     envOpt("FRIEND_SITE_URL", ""),
		Twitter:           envOpt("TWITTER", ""),
		CopyrightStart:    envInt("COPYRIGHT_START", 2022),
		ProviderRulePost:  int64(envInt("PROVIDER_RULE_POST", 6797)),
		PremiumPost:       int64(envInt("PREMIUM_POST", 6800)),
		AdPost:            int64(envInt("AD_POST", 361666)),
		AboutPost:         int64(envInt("ABOUT_POST", 68)),
		TermsPost:         int64(envInt("TERMS_POST", 1)),
	}
	if u, err := url.Parse(c.SiteURL); err == nil {
		c.SiteHost = u.Host
	}
	for _, o := range strings.Split(env("PAYMENT_ORIGINS", ""), ",") {
		if o = strings.TrimSpace(o); o != "" {
			c.PaymentOrigins = append(c.PaymentOrigins, strings.TrimRight(o, "/"))
		}
	}
	return c
}
