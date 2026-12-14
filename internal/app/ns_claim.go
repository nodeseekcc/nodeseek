package app

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
)

const nsClaimTTL = 15 * time.Minute
const nsClaimCookie = "ns_claim_session"

// Do not allow claiming an ordinary, privileged or already activated account.
const nsAvailable = `ns_uid IS NOT NULL AND ns_claimed_at IS NULL
 AND password_hash='!nodeseek' AND email IS NULL AND NOT is_admin
 AND NOT EXISTS (SELECT 1 FROM member_roles mr JOIN roles r ON r.id=mr.role_id
                 WHERE mr.member_id=members.id AND r.name IN ('admin','creater'))
 AND (suspended_until IS NULL OR suspended_until<=now())`

type nsProfile struct {
	Local  int64
	Remote int64
	Name   string
}

func (a *App) nsAvailableProfile(ctx context.Context, id int64) (nsProfile, error) {
	var p nsProfile
	err := a.db.QueryRow(ctx, `SELECT id,ns_uid,name FROM members WHERE id=$1 AND `+nsAvailable, id).Scan(&p.Local, &p.Remote, &p.Name)
	return p, err
}

func (a *App) nsClaimTarget(w http.ResponseWriter, r *http.Request) (nsProfile, bool) {
	id, err := strconv.ParseInt(chi.URLParam(r, "uid"), 10, 64)
	if err != nil || id <= 0 || r.Header.Get("X-NS-Claim") != "1" {
		writeJSON(w, fail("认领请求无效"))
		return nsProfile{}, false
	}
	ctx := r.Context()
	if !a.rateLimit(ctx, "ns-claim:"+clientIP(r), 20, 10*time.Minute) || !a.rateLimit(ctx, "ns-target:"+itoa(id), 30, 10*time.Minute) {
		writeJSON(w, fail("尝试过于频繁，请稍后再试"))
		return nsProfile{}, false
	}
	p, err := a.nsAvailableProfile(ctx, id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			writeJSON(w, fail("该账户已被认领或暂不可认领"))
		} else {
			a.serverError(w, err)
		}
		return nsProfile{}, false
	}
	return p, true
}

func (p nsProfile) key(secret string) string {
	return "ns:claim:" + itoa(p.Local) + ":" + itoa(p.Remote) + ":" + secret
}

func (a *App) nsPrepare(w http.ResponseWriter, r *http.Request) {
	p, okTarget := a.nsClaimTarget(w, r)
	if !okTarget {
		return
	}
	u, err := url.Parse(a.cfg.SiteURL)
	if err != nil || u.Hostname() == "" || (u.Scheme != "https" && u.Scheme != "http") || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" {
		writeJSON(w, fail("本站主页地址配置有误"))
		return
	}
	// Only the public half is pasted into the README. A reader of the
	// public profile cannot redeem it from another browser.
	secret := randHex(32)
	link := a.cfg.SiteURL + "/#ns-claim=" + randHex(24)
	if err := a.rdb.Set(r.Context(), p.key(secret), link, nsClaimTTL).Err(); err != nil {
		writeJSON(w, fail("暂时无法发起认领"))
		return
	}
	http.SetCookie(w, &http.Cookie{Name: nsClaimCookie, Value: secret, Path: "/api/account/nodeseek/" + itoa(p.Local) + "/", MaxAge: int(nsClaimTTL.Seconds()), HttpOnly: true, SameSite: http.SameSiteStrictMode, Secure: a.cfg.CookieSecure})
	writeJSON(w, ok(obj{"link": link}))
}

func (a *App) nsClaim(w http.ResponseWriter, r *http.Request) {
	p, okTarget := a.nsClaimTarget(w, r)
	if !okTarget {
		return
	}
	var body struct{ Password string }
	if decodeJSON(r, &body) != nil || !passwordRe.MatchString(body.Password) {
		writeJSON(w, fail("密码需为 6–18 位字母、数字或 . _ -"))
		return
	}
	ctx := r.Context()
	expired := func() { writeJSON(w, fail("验证链接已失效，请在当前浏览器重新生成")) }
	cookie, err := r.Cookie(nsClaimCookie)
	if err != nil || len(cookie.Value) != 64 {
		expired()
		return
	}
	key := p.key(cookie.Value)
	link, err := a.rdb.Get(ctx, key).Result()
	if err != nil || !strings.HasPrefix(link, a.cfg.SiteURL+"/#ns-claim=") {
		expired()
		return
	}
	found, err := a.nsHasProof(ctx, p.Remote, link)
	if err != nil {
		writeJSON(w, fail("暂时无法通过 WARP 读取 NodeSeek 主页，请稍后重试"))
		return
	}
	if !found {
		writeJSON(w, fail("未在对应的 NodeSeek 主页 README 找到完整验证链接，请单独放一行并保存后重试"))
		return
	}
	hash, err := hashPassword(body.Password)
	if err != nil {
		a.serverError(w, err)
		return
	}
	// Recheck expiration after network I/O. Conditional UPDATE also arbitrates
	// distinct browser challenges that were both published in one README.
	if value, err := a.rdb.GetDel(ctx, key).Result(); err != nil || value != link {
		expired()
		return
	}
	result, err := a.db.Exec(ctx, `UPDATE members SET password_hash=$3,ns_claimed_at=now()
  WHERE id=$1 AND ns_uid=$2 AND `+nsAvailable, p.Local, p.Remote, hash)
	if err != nil {
		a.serverError(w, err)
		return
	}
	if result.RowsAffected() != 1 {
		writeJSON(w, fail("该账户已被认领或暂不可认领"))
		return
	}
	if err := a.createSession(ctx, w, r, p.Local); err != nil {
		writeJSON(w, ok(obj{"redirect": "/signIn.html", "message": "认领成功，请使用新密码登录"}))
		return
	}
	writeJSON(w, ok(obj{"redirect": "/space/" + itoa(p.Local)}))
}
