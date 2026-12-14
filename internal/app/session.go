package app

import (
	"context"
	"crypto/rand"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

const sessionCookie = "session"

type ctxKey int

const userKey ctxKey = 1

func currentUser(r *http.Request) *Member {
	m, _ := r.Context().Value(userKey).(*Member)
	return m
}

func randHex(n int) string {
	b := make([]byte, n)
	rand.Read(b)
	return hex.EncodeToString(b)
}

func randToken(n int) string {
	const alphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789"
	b := make([]byte, n)
	rand.Read(b)
	for i := range b {
		b[i] = alphabet[int(b[i])%len(alphabet)]
	}
	return string(b)
}

func itoa[T ~int | ~int64](v T) string { return strconv.FormatInt(int64(v), 10) }

// ---- sessions (Redis) ---------------------------------------------------

func (a *App) createSession(ctx context.Context, w http.ResponseWriter, r *http.Request, uid int64) error {
	tok := randHex(32)
	pipe := a.rdb.TxPipeline()
	pipe.Set(ctx, "sess:"+tok, uid, a.cfg.SessionTTL)
	pipe.SAdd(ctx, "usess:"+itoa(uid), tok)
	pipe.Expire(ctx, "usess:"+itoa(uid), a.cfg.SessionTTL)
	if _, err := pipe.Exec(ctx); err != nil {
		return err
	}
	http.SetCookie(w, &http.Cookie{
		Name: sessionCookie, Value: tok, Path: "/", HttpOnly: true,
		Secure: a.cfg.CookieSecure, SameSite: http.SameSiteLaxMode,
		MaxAge: int(a.cfg.SessionTTL.Seconds()),
	})
	a.db.Exec(ctx, `INSERT INTO signin_history (member_id, ip) VALUES ($1,$2)`, uid, clientIP(r))
	a.db.Exec(ctx, `UPDATE members SET last_active_at=now() WHERE id=$1`, uid)
	// device trust + csrf tokens consumed by postLogin.js
	w.Header().Set("x-security-token", randToken(16)+"."+randToken(24))
	w.Header().Set("x-csrf-token", randHex(16))
	return nil
}

func (a *App) destroySession(ctx context.Context, w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(sessionCookie); err == nil && c.Value != "" {
		if uid, err := a.rdb.Get(ctx, "sess:"+c.Value).Result(); err == nil {
			a.rdb.SRem(ctx, "usess:"+uid, c.Value)
		}
		a.rdb.Del(ctx, "sess:"+c.Value)
	}
	http.SetCookie(w, &http.Cookie{Name: sessionCookie, Value: "", Path: "/", MaxAge: -1, HttpOnly: true})
}

// destroyOtherSessions invalidates every session of uid except keep.
func (a *App) destroyOtherSessions(ctx context.Context, uid int64, keep string) {
	key := "usess:" + itoa(uid)
	toks, _ := a.rdb.SMembers(ctx, key).Result()
	for _, t := range toks {
		if t != keep {
			a.rdb.Del(ctx, "sess:"+t)
			a.rdb.SRem(ctx, key, t)
		}
	}
}

func (a *App) sessionMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/static/") || strings.HasPrefix(r.URL.Path, "/assets/") {
			next.ServeHTTP(w, r)
			return
		}
		c, err := r.Cookie(sessionCookie)
		if err == nil && c.Value != "" && len(c.Value) <= 128 {
			ctx := r.Context()
			uid, err := a.rdb.Get(ctx, "sess:"+c.Value).Int64()
			if err == nil {
				m, err := a.loadMember(ctx, uid)
				if err == nil && m != nil {
					r = r.WithContext(context.WithValue(ctx, userKey, m))
				}
			}
		}
		next.ServeHTTP(w, r)
	})
}

const memberCols = `id, name, email, phone, password_hash, coin, stardust, bio, signature, signature_html, readme,
	is_admin, telegram_id, otp_secret, otp_enabled, custom_style, style_updated, suspended_until, hide_all,
	n_post, n_comment, n_follows, n_fans, n_collection, created_at`

func scanMember(row pgx.Row) (*Member, error) {
	m := &Member{}
	err := row.Scan(&m.ID, &m.Name, &m.Email, &m.Phone, &m.PasswordHash, &m.Coin, &m.Stardust, &m.Bio,
		&m.Signature, &m.SignatureHTML, &m.Readme, &m.IsAdmin, &m.TelegramID, &m.OTPSecret, &m.OTPEnabled,
		&m.CustomStyle, &m.StyleUpdated, &m.SuspendedUntil, &m.HideAll, &m.NPost, &m.NComment, &m.NFollows,
		&m.NFans, &m.NCollection, &m.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return m, err
}

func (a *App) loadMember(ctx context.Context, uid int64) (*Member, error) {
	m, err := scanMember(a.db.QueryRow(ctx, `SELECT `+memberCols+` FROM members WHERE id=$1`, uid))
	if err != nil || m == nil {
		return m, err
	}
	m.Roles, err = a.memberRoles(ctx, uid)
	return m, err
}

func (a *App) memberByName(ctx context.Context, name string) (*Member, error) {
	m, err := scanMember(a.db.QueryRow(ctx, `SELECT `+memberCols+` FROM members WHERE lower(name)=lower($1)`, name))
	if err != nil || m == nil {
		return m, err
	}
	m.Roles, err = a.memberRoles(ctx, m.ID)
	return m, err
}

func (a *App) memberRoles(ctx context.Context, uid int64) ([]Role, error) {
	rows, err := a.db.Query(ctx, `SELECT r.id, r.name, r.display_text, mr.created_at FROM member_roles mr
		JOIN roles r ON r.id=mr.role_id WHERE mr.member_id=$1 ORDER BY r.id`, uid)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	roles := []Role{}
	for rows.Next() {
		var r Role
		var t time.Time
		if err := rows.Scan(&r.ID, &r.Name, &r.DisplayText, &t); err != nil {
			return nil, err
		}
		r.CreatedAt = isoTime(t)
		roles = append(roles, r)
	}
	return roles, rows.Err()
}

// rolesFor loads roles for several members at once (display only).
func (a *App) rolesFor(ctx context.Context, ids []int64) map[int64][]Role {
	out := map[int64][]Role{}
	if len(ids) == 0 {
		return out
	}
	rows, err := a.db.Query(ctx, `SELECT mr.member_id, r.name, r.display_text FROM member_roles mr
		JOIN roles r ON r.id=mr.role_id WHERE mr.member_id = ANY($1) ORDER BY r.id`, ids)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var r Role
		if rows.Scan(&id, &r.Name, &r.DisplayText) == nil {
			out[id] = append(out[id], r)
		}
	}
	return out
}

// ---- request helpers ----------------------------------------------------

func isMobile(r *http.Request) bool {
	ua := strings.ToLower(r.UserAgent())
	for _, k := range []string{"mobile", "android", "iphone", "ipod", "windows phone", "blackberry", "opera mini"} {
		if strings.Contains(ua, k) {
			return true
		}
	}
	return false
}

func isDark(r *http.Request) bool {
	c, err := r.Cookie("colorscheme")
	return err == nil && c.Value == "dark"
}

func clientIP(r *http.Request) string {
	ip := r.RemoteAddr
	if i := strings.LastIndex(ip, ":"); i > 0 && !strings.Contains(ip[i:], "]") {
		ip = ip[:i]
	}
	return strings.Trim(ip, "[]")
}

type obj = map[string]any

func ok(extra obj) obj {
	m := obj{"success": true}
	for k, v := range extra {
		m[k] = v
	}
	return m
}

func fail(msg string) obj { return obj{"success": false, "message": msg} }

func writeJSON(w http.ResponseWriter, v any) { writeJSONStatus(w, 200, v) }

func writeJSONStatus(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	enc.Encode(v)
}

// decodeJSON reads a JSON body leniently (content-type is not required).
func decodeJSON(r *http.Request, v any) error {
	b, err := io.ReadAll(io.LimitReader(r.Body, 4<<20))
	if err != nil {
		return err
	}
	if len(strings.TrimSpace(string(b))) == 0 {
		return errors.New("empty body")
	}
	d := json.NewDecoder(strings.NewReader(string(b)))
	d.UseNumber()
	return d.Decode(v)
}

// flexInt accepts JSON numbers and numeric strings.
type flexInt struct {
	V     int64
	Valid bool
}

func (f *flexInt) UnmarshalJSON(b []byte) error {
	s := strings.Trim(strings.TrimSpace(string(b)), `"`)
	if s == "" || s == "null" {
		return nil
	}
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		fv, ferr := strconv.ParseFloat(s, 64)
		if ferr != nil || fv != float64(int64(fv)) {
			return nil
		}
		n = int64(fv)
	}
	f.V, f.Valid = n, true
	return nil
}

func (a *App) auth(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if currentUser(r) == nil {
			writeJSON(w, fail("用户未登录"))
			return
		}
		h(w, r)
	}
}

func (a *App) admin(h http.HandlerFunc) http.HandlerFunc {
	return a.auth(func(w http.ResponseWriter, r *http.Request) {
		if !currentUser(r).Admin() {
			writeJSON(w, fail("权限不足"))
			return
		}
		h(w, r)
	})
}

// originCheck rejects cross-site state-changing requests (the legacy
// front-end sends no CSRF token on most calls).
func (a *App) originCheck(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodOptions {
			if site := r.Header.Get("Sec-Fetch-Site"); site == "cross-site" {
				writeJSONStatus(w, 403, fail("跨站请求被拒绝"))
				return
			}
			if o := r.Header.Get("Origin"); o != "" && o != "null" {
				u, err := url.Parse(o)
				if err != nil || (u.Host != r.Host && !strings.EqualFold(o, a.cfg.SiteURL)) {
					writeJSONStatus(w, 403, fail("跨站请求被拒绝"))
					return
				}
			}
		}
		next.ServeHTTP(w, r)
	})
}

// signed verifies x-dynamic-sign when VERIFY_DYNAMIC_SIGN is enabled.
func (a *App) signed(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !a.cfg.VerifyDynamicSign {
			h(w, r)
			return
		}
		sig := r.Header.Get("x-dynamic-sign")
		body, _ := io.ReadAll(io.LimitReader(r.Body, 4<<20))
		r.Body = io.NopCloser(strings.NewReader(string(body)))
		scheme := "http"
		if r.TLS != nil {
			scheme = "https"
		}
		if p := r.Header.Get("X-Forwarded-Proto"); p != "" {
			scheme = strings.TrimSpace(strings.Split(p, ",")[0])
		}
		full := scheme + "://" + r.Host + r.URL.RequestURI()
		sum := sha1.Sum([]byte(r.Method + "\n\n" + full + "\n\n" + r.UserAgent() + "\n\n" + string(body)))
		// plain-HTTP origins have no crypto.subtle and send a constant
		if sig != hex.EncodeToString(sum[:]) && !(scheme == "http" && sig == strings.Repeat("a", 40)) {
			writeJSONStatus(w, 403, fail("签名错误"))
			return
		}
		h(w, r)
	}
}

// rateLimit allows n events per window for key; returns false when exceeded.
func (a *App) rateLimit(ctx context.Context, key string, n int64, window time.Duration) bool {
	k := "rl:" + key
	c, err := a.rdb.Incr(ctx, k).Result()
	if err != nil {
		return true
	}
	if c == 1 {
		a.rdb.Expire(ctx, k, window)
	}
	return c <= n
}
