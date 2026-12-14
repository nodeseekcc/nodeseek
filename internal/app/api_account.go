package app

import (
	"context"
	"crypto/hmac"
	"crypto/pbkdf2"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/tls"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"math/big"
	"net"
	"net/http"
	"net/smtp"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"crypto/rand"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/pquerna/otp/totp"
	"golang.org/x/crypto/bcrypt"
)

var (
	usernameRe = regexp.MustCompile(`^[一-龥a-zA-Z0-9-]{2,15}$`)
	passwordRe = regexp.MustCompile(`^[0-9a-zA-Z._-]{6,18}$`)
	emailRe    = regexp.MustCompile(`^[^\s@]+@[^\s@]+\.[^\s@]+$`)
)

func hashPassword(p string) (string, error) {
	b, err := bcrypt.GenerateFromPassword([]byte(p), bcrypt.DefaultCost)
	return string(b), err
}

func checkPassword(hash, p string) bool {
	if strings.HasPrefix(hash, legacyPBKDF2Prefix) {
		return checkLegacyPassword(hash, p)
	}
	return bcrypt.CompareHashAndPassword([]byte(hash), []byte(p)) == nil
}

// Passwords imported from Discourse are stored as
// "dpbkdf2$<iterations>$<salt>$<hex sha256 pbkdf2, 32 bytes>" (the salt string
// itself is the PBKDF2 salt) and are re-hashed with bcrypt on the next login.
const legacyPBKDF2Prefix = "dpbkdf2$"

func checkLegacyPassword(hash, p string) bool {
	parts := strings.Split(strings.TrimPrefix(hash, legacyPBKDF2Prefix), "$")
	if len(parts) != 3 || p == "" {
		return false
	}
	iter, err := strconv.Atoi(parts[0])
	if err != nil || iter < 1 || iter > 10_000_000 {
		return false
	}
	want, err := hex.DecodeString(parts[2])
	if err != nil || len(want) != 32 {
		return false
	}
	got, err := pbkdf2.Key(sha256.New, p, []byte(parts[1]), iter, 32)
	return err == nil && subtle.ConstantTimeCompare(got, want) == 1
}

// verifyTurnstile checks a Cloudflare Turnstile token. Without a configured
// secret every token is accepted (development mode).
func (a *App) verifyTurnstile(ctx context.Context, token, ip string) bool {
	if a.cfg.TurnstileSecret == "" {
		return true
	}
	if token == "" {
		return false
	}
	form := url.Values{"secret": {a.cfg.TurnstileSecret}, "response": {token}, "remoteip": {ip}}
	req, _ := http.NewRequestWithContext(ctx, "POST", "https://challenges.cloudflare.com/turnstile/v0/siteverify", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	cl := &http.Client{Transport: a.warp.transport, Timeout: 10 * time.Second}
	resp, err := cl.Do(req)
	if err != nil {
		log.Printf("turnstile: %v", err)
		return false
	}
	defer resp.Body.Close()
	var out struct {
		Success bool `json:"success"`
	}
	json.NewDecoder(resp.Body).Decode(&out)
	return out.Success
}

// ---- sign in ------------------------------------------------------------

func (a *App) apiSignIn(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var body struct {
		Username   string `json:"username"`
		Password   string `json:"password"`
		OtpCode    string `json:"otp_code"`
		OtpSession string `json:"otp_session"`
	}
	if decodeJSON(r, &body) != nil {
		writeJSON(w, fail("请求格式错误"))
		return
	}
	ip := clientIP(r)
	if msg := a.checkLogin(ctx, ip); msg != "" {
		writeJSON(w, fail(msg))
		return
	}
	if body.OtpSession != "" {
		uidStr, err := a.rdb.Get(ctx, "otpsess:"+body.OtpSession).Result()
		if err != nil {
			writeJSON(w, obj{"success": false, "error": "OTP_EXPIRED_OR_NOT_EXIST", "message": "两步验证已过期，请重新登录"})
			return
		}
		uid, _ := strconv.ParseInt(uidStr, 10, 64)
		m, err := a.loadMember(ctx, uid)
		if err != nil || m == nil || m.OTPSecret == nil {
			writeJSON(w, obj{"success": false, "error": "OTP_EXPIRED_OR_NOT_EXIST", "message": "两步验证已过期，请重新登录"})
			return
		}
		if !a.rateLimit(ctx, "otp:"+uidStr, 10, 10*time.Minute) {
			writeJSON(w, fail("尝试次数过多，请稍后再试"))
			return
		}
		if !totp.Validate(strings.TrimSpace(body.OtpCode), *m.OTPSecret) {
			resp := fail("验证码错误")
			if m.Email != nil {
				resp["redirectEmail"] = "/emailSignIn.html?email=" + url.QueryEscape(*m.Email)
			}
			writeJSON(w, resp)
			return
		}
		a.rdb.Del(ctx, "otpsess:"+body.OtpSession)
		a.finishSignIn(w, r, m)
		return
	}
	if !a.rateLimit(ctx, "signin:"+ip, 20, 10*time.Minute) {
		writeJSON(w, fail("尝试次数过多，请稍后再试"))
		return
	}
	if !a.verifyTurnstile(ctx, r.Header.Get("x-captcha-token"), ip) {
		writeJSON(w, fail("人机验证失败，请重试"))
		return
	}
	name := strings.TrimSpace(body.Username)
	if name == "" || body.Password == "" {
		writeJSON(w, fail("用户名或密码不能为空"))
		return
	}
	var m *Member
	var err error
	if strings.Contains(name, "@") {
		var uid int64
		if a.db.QueryRow(ctx, `SELECT id FROM members WHERE lower(email)=lower($1)`, name).Scan(&uid) == nil {
			m, err = a.loadMember(ctx, uid)
		}
	} else {
		m, err = a.memberByName(ctx, name)
	}
	if err != nil {
		writeJSON(w, fail("服务器错误"))
		return
	}
	if m == nil || !checkPassword(m.PasswordHash, body.Password) {
		a.loginFailed(ctx, ip, body.Username)
		writeJSON(w, fail("用户名或密码错误"))
		return
	}
	if strings.HasPrefix(m.PasswordHash, legacyPBKDF2Prefix) {
		if h, err := hashPassword(body.Password); err == nil {
			a.db.Exec(ctx, `UPDATE members SET password_hash=$2 WHERE id=$1`, m.ID, h)
		}
	}
	if m.OTPEnabled && m.OTPSecret != nil {
		sess := randHex(24)
		a.rdb.Set(ctx, "otpsess:"+sess, m.ID, 5*time.Minute)
		writeJSON(w, obj{"success": true, "need2FA": true, "otpSession": sess})
		return
	}
	a.finishSignIn(w, r, m)
}

func (a *App) finishSignIn(w http.ResponseWriter, r *http.Request, m *Member) {
	if err := a.createSession(r.Context(), w, r, m.ID); err != nil {
		writeJSON(w, fail("登录失败"))
		return
	}
	writeJSON(w, obj{"success": true, "redirect": "/"})
}

func (a *App) apiSignOut(w http.ResponseWriter, r *http.Request) {
	a.destroySession(r.Context(), w, r)
	if r.Method == http.MethodGet {
		http.Redirect(w, r, "/", http.StatusFound)
		return
	}
	writeJSON(w, ok(nil))
}

// ---- email verification codes ------------------------------------------

func sixDigits() string {
	n, _ := rand.Int(rand.Reader, big.NewInt(1000000))
	return fmt.Sprintf("%06d", n.Int64())
}

func (a *App) sendMail(to, subject, body string) error {
	if a.cfg.SMTPHost == "" {
		log.Printf("[mail] to=%s subject=%q body=%q (SMTP not configured)", to, subject, body)
		return nil
	}
	from := a.cfg.SMTPFrom
	if from == "" {
		from = a.cfg.SMTPUser
	}
	msg := "From: " + from + "\r\nTo: " + to + "\r\nSubject: =?UTF-8?B?" + b64(subject) + "?=\r\n" +
		"MIME-Version: 1.0\r\nContent-Type: text/plain; charset=UTF-8\r\n\r\n" + body
	addr := net.JoinHostPort(a.cfg.SMTPHost, strconv.Itoa(a.cfg.SMTPPort))
	auth := smtp.PlainAuth("", a.cfg.SMTPUser, a.cfg.SMTPPass, a.cfg.SMTPHost)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	conn, err := a.warp.dial(ctx, "tcp", addr)
	if err != nil {
		return err
	}
	defer conn.Close()
	deadline, _ := ctx.Deadline()
	if err = conn.SetDeadline(deadline); err != nil {
		return err
	}
	tlsConfig := &tls.Config{ServerName: a.cfg.SMTPHost}
	if a.cfg.SMTPPort == 465 {
		conn = tls.Client(conn, tlsConfig)
	}
	c, err := smtp.NewClient(conn, a.cfg.SMTPHost)
	if err != nil {
		return err
	}
	defer c.Close()
	if a.cfg.SMTPPort != 465 {
		if err = c.StartTLS(tlsConfig); err != nil {
			return err
		}
	}
	if err := c.Auth(auth); err != nil {
		return err
	}
	if err := c.Mail(extractAddr(from)); err != nil {
		return err
	}
	if err := c.Rcpt(to); err != nil {
		return err
	}
	wc, err := c.Data()
	if err != nil {
		return err
	}
	if _, err := wc.Write([]byte(msg)); err != nil {
		return err
	}
	if err := wc.Close(); err != nil {
		return err
	}
	return c.Quit()
}

func extractAddr(s string) string {
	if i := strings.Index(s, "<"); i >= 0 {
		return strings.Trim(s[i:], "<> ")
	}
	return s
}

func (a *App) apiEmail(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var body struct {
		Email string `json:"email"`
		Mode  string `json:"mode"`
		Token string `json:"token"`
	}
	if decodeJSON(r, &body) != nil {
		writeJSON(w, fail("请求格式错误"))
		return
	}
	email := strings.TrimSpace(strings.ToLower(body.Email))
	me := currentUser(r)
	if body.Mode == "" {
		body.Mode = "register"
	}
	switch body.Mode {
	case "register", "totp":
	case "password":
		if me == nil || me.Email == nil {
			writeJSON(w, fail("账号未绑定邮箱"))
			return
		}
		email = strings.ToLower(*me.Email)
	case "email":
		if me == nil {
			writeJSON(w, fail("用户未登录"))
			return
		}
	default:
		writeJSON(w, fail("错误的验证类型"))
		return
	}
	if !emailRe.MatchString(email) {
		writeJSON(w, fail("邮箱格式错误"))
		return
	}
	if !a.verifyTurnstile(ctx, body.Token, clientIP(r)) {
		writeJSON(w, fail("人机验证失败，请重试"))
		return
	}
	var exists bool
	a.db.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM members WHERE lower(email)=$1)`, email).Scan(&exists)
	switch body.Mode {
	case "register", "email":
		if exists {
			writeJSON(w, fail("该邮箱已被使用"))
			return
		}
	case "totp":
		if !exists {
			// do not reveal; pretend success
			writeJSON(w, ok(nil))
			return
		}
	}
	if !a.rateLimit(ctx, "mail:"+email, 1, time.Minute) || !a.rateLimit(ctx, "mailip:"+clientIP(r), 20, time.Hour) {
		writeJSON(w, fail("发送过于频繁，请稍后再试"))
		return
	}
	code := sixDigits()
	a.rdb.Set(ctx, "ecode:"+body.Mode+":"+email, code, 10*time.Minute)
	a.rdb.Del(ctx, "ecodetry:"+body.Mode+":"+email)
	if err := a.sendMail(email, a.cfg.SiteName+" 验证码", "你的验证码是 "+code+" ，10分钟内有效。如非本人操作请忽略本邮件。"); err != nil {
		log.Printf("send mail: %v", err)
		writeJSON(w, fail("邮件发送失败"))
		return
	}
	writeJSON(w, ok(nil))
}

// checkEmailCode validates and consumes a code.
func (a *App) checkEmailCode(ctx context.Context, mode, email, code string) bool {
	email = strings.ToLower(strings.TrimSpace(email))
	k := "ecode:" + mode + ":" + email
	if n, _ := a.rdb.Incr(ctx, "ecodetry:"+mode+":"+email).Result(); n > 10 {
		a.rdb.Del(ctx, k)
		return false
	}
	a.rdb.Expire(ctx, "ecodetry:"+mode+":"+email, 10*time.Minute)
	v, err := a.rdb.Get(ctx, k).Result()
	if err != nil || v == "" || v != strings.TrimSpace(code) {
		return false
	}
	a.rdb.Del(ctx, k)
	return true
}

func (a *App) apiEmailSignIn(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var body struct {
		Email string `json:"email"`
		Code  string `json:"code"`
	}
	if decodeJSON(r, &body) != nil {
		writeJSON(w, fail("请求格式错误"))
		return
	}
	if msg := a.checkLogin(ctx, clientIP(r)); msg != "" {
		writeJSON(w, fail(msg))
		return
	}
	if !a.checkEmailCode(ctx, "totp", body.Email, body.Code) {
		writeJSON(w, fail("验证码错误或已过期"))
		return
	}
	var uid int64
	if a.db.QueryRow(ctx, `SELECT id FROM members WHERE lower(email)=lower($1)`, strings.TrimSpace(body.Email)).Scan(&uid) != nil {
		writeJSON(w, fail("用户不存在"))
		return
	}
	m, _ := a.loadMember(ctx, uid)
	if m == nil {
		writeJSON(w, fail("用户不存在"))
		return
	}
	a.finishSignIn(w, r, m)
}

// ---- register -----------------------------------------------------------

func (a *App) inviteRequired(ctx context.Context) bool {
	return a.setting(ctx, "invite_required") == "true"
}

func (a *App) apiRegister(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var body struct {
		Username   string `json:"username"`
		Password   string `json:"password"`
		Email      string `json:"email"`
		Captcha    string `json:"captcha"`
		InviteCode string `json:"inviteCode"`
	}
	if decodeJSON(r, &body) != nil {
		writeJSON(w, fail("请求格式错误"))
		return
	}
	name := strings.TrimSpace(body.Username)
	email := strings.ToLower(strings.TrimSpace(body.Email))
	switch {
	case !usernameRe.MatchString(name):
		writeJSON(w, fail("用户名只能包含中文、字母、数字和-，长度2-15"))
		return
	case !passwordRe.MatchString(body.Password):
		writeJSON(w, fail("密码只能包含字母、数字和._-，长度6-18"))
		return
	case !emailRe.MatchString(email):
		writeJSON(w, fail("邮箱格式错误"))
		return
	}
	needInvite := a.inviteRequired(ctx)
	code := strings.TrimSpace(body.InviteCode)
	if needInvite && code == "" {
		writeJSON(w, fail("请填写邀请码"))
		return
	}
	regIP := clientIP(r)
	if msg := a.checkRegister(ctx, regIP, email); msg != "" {
		writeJSON(w, fail(msg))
		return
	}
	if !a.checkEmailCode(ctx, "register", email, body.Captcha) {
		writeJSON(w, fail("邮箱验证码错误或已过期"))
		return
	}
	hash, err := hashPassword(body.Password)
	if err != nil {
		writeJSON(w, fail("服务器错误"))
		return
	}
	var uid int64
	err = a.withTx(ctx, func(tx pgx.Tx) error {
		var taken bool
		tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM members WHERE lower(name)=lower($1))`, name).Scan(&taken)
		if taken {
			return errors.New("用户名已被使用")
		}
		tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM members WHERE lower(email)=$1)`, email).Scan(&taken)
		if taken {
			return errors.New("该邮箱已被使用")
		}
		var inviter *int64
		if needInvite {
			var owner int64
			err := tx.QueryRow(ctx, `SELECT member_id FROM invite_codes WHERE code=$1 AND used_by IS NULL FOR UPDATE`, code).Scan(&owner)
			if err != nil {
				return errors.New("邀请码无效或已被使用")
			}
			inviter = &owner
		}
		if err := tx.QueryRow(ctx, `INSERT INTO members (name, email, password_hash, invited_by, register_ip) VALUES ($1,$2,$3,$4,$5) RETURNING id`,
			name, email, hash, inviter, regIP).Scan(&uid); err != nil {
			return err
		}
		if inviter != nil {
			tx.Exec(ctx, `UPDATE invite_codes SET used_by=$2, used_at=now() WHERE code=$1`, code, uid)
		}
		// the very first account administers the site
		var count int
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(87342003)`); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM members WHERE ns_uid IS NULL`).Scan(&count); err != nil {
			return err
		}
		if count == 1 {
			tx.Exec(ctx, `UPDATE members SET is_admin=true WHERE id=$1`, uid)
			tx.Exec(ctx, `INSERT INTO member_roles (member_id, role_id) SELECT $1, id FROM roles WHERE name IN ('creater','admin')`, uid)
		}
		return nil
	})
	if err != nil {
		writeJSON(w, fail(err.Error()))
		return
	}
	a.invalidateStats(ctx)
	m, _ := a.loadMember(ctx, uid)
	a.finishSignIn(w, r, m)
}

// ---- profile ------------------------------------------------------------

func (a *App) isFollowing(ctx context.Context, me *Member, uid int64) bool {
	if me == nil {
		return false
	}
	var f bool
	a.db.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM follows WHERE follower_id=$1 AND followee_id=$2)`, me.ID, uid).Scan(&f)
	return f
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func publicUser(m *Member, followed bool) obj {
	return obj{
		"member_id": m.ID, "member_name": m.Name, "isAdmin": boolInt(m.Admin()), "rank": m.Rank(),
		"coin": m.Coin, "stardust": m.Stardust, "bio": m.Bio, "created_at": isoTime(m.CreatedAt),
		"nPost": m.NPost, "nComment": m.NComment, "follows": m.NFollows, "fans": m.NFans,
		"created_at_str": daysAgo(m.CreatedAt), "followed": followed,
	}
}

func (a *App) apiGetInfo(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	uid, err := strconv.ParseInt(chi.URLParam(r, "uid"), 10, 64)
	if err != nil {
		writeJSON(w, fail("用户不存在"))
		return
	}
	m, err := a.loadMember(ctx, uid)
	if err != nil || m == nil {
		writeJSON(w, fail("用户不存在"))
		return
	}
	me := currentUser(r)
	q := r.URL.Query()
	d := publicUser(m, a.isFollowing(ctx, me, uid))
	d["roles"] = rolesOrEmpty(m.Roles)
	if q.Get("readme") == "1" {
		d["readme"] = m.Readme
	}
	self := me != nil && me.ID == uid
	if q.Get("signature") == "1" && self {
		d["signature_markdown"] = m.Signature
	}
	if q.Get("phone") == "1" && self {
		d["phone"] = m.Phone
	}
	if self {
		d["collectionCount"] = m.NCollection
	}
	writeJSON(w, obj{"success": true, "detail": d})
}

func (a *App) apiFind(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	me := currentUser(r)
	if me == nil {
		writeJSON(w, fail("用户未登录"))
		return
	}
	q := strings.TrimSpace(chi.URLParam(r, "q"))
	if dq, err := url.PathUnescape(q); err == nil {
		q = dq
	}
	if q == "" || q == "null" {
		writeJSON(w, obj{"success": true, "memberList": []any{}})
		return
	}
	rows, err := a.db.Query(ctx, `SELECT id FROM members WHERE name ILIKE $1 ORDER BY id LIMIT 50`, "%"+likeEscape(q)+"%")
	if err != nil {
		writeJSON(w, fail("搜索用户失败"))
		return
	}
	var ids []int64
	for rows.Next() {
		var id int64
		rows.Scan(&id)
		ids = append(ids, id)
	}
	rows.Close()
	list := []obj{}
	for _, id := range ids {
		if m, _ := a.loadMember(ctx, id); m != nil {
			u := publicUser(m, a.isFollowing(ctx, me, id))
			delete(u, "isAdmin")
			list = append(list, u)
		}
	}
	writeJSON(w, obj{"success": true, "memberList": list})
}

var astralRe = regexp.MustCompile(`[\x{10000}-\x{10FFFF}]`)

func (a *App) apiIntroduction(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	me := currentUser(r)
	var body struct {
		Bio       *string `json:"bio"`
		Signature *string `json:"signature"`
		Readme    *string `json:"readme"`
	}
	if decodeJSON(r, &body) != nil {
		writeJSON(w, fail("请求格式错误"))
		return
	}
	bio, sig, readme := strings.TrimSpace(derefStr(body.Bio)), derefStr(body.Signature), derefStr(body.Readme)
	if utf8.RuneCountInString(bio) > 64 {
		writeJSON(w, fail("一句话介绍不能超过64个字符"))
		return
	}
	if utf8.RuneCountInString(sig) > 400 {
		writeJSON(w, fail("签名过长"))
		return
	}
	if utf8.RuneCountInString(readme) > 20000 {
		writeJSON(w, fail("readme过长"))
		return
	}
	if astralRe.MatchString(sig) {
		writeJSON(w, fail("签名只支持Unicode 1.1，不支持扩展emoji"))
		return
	}
	var sigHTML *string
	if strings.TrimSpace(sig) != "" {
		h, err := a.md.Render(sig)
		if err != nil {
			writeJSON(w, fail(err.Error()))
			return
		}
		if strings.Contains(h, "<blockquote>") {
			writeJSON(w, fail("签名不允许使用引用"))
			return
		}
		if strings.Contains(h, "<img") {
			writeJSON(w, fail("签名不允许使用图片"))
			return
		}
		sigHTML = &h
	}
	nullable := func(s string) *string {
		if s == "" {
			return nil
		}
		return &s
	}
	_, err := a.db.Exec(ctx, `UPDATE members SET bio=$2, signature=$3, signature_html=$4, readme=$5 WHERE id=$1`,
		me.ID, nullable(bio), nullable(sig), sigHTML, nullable(readme))
	if err != nil {
		writeJSON(w, fail("更新失败"))
		return
	}
	writeJSON(w, ok(nil))
}

func (a *App) apiSignInHistory(w http.ResponseWriter, r *http.Request) {
	rows, err := a.db.Query(r.Context(), `SELECT ip, created_at FROM signin_history WHERE member_id=$1 ORDER BY id DESC LIMIT 10`, currentUser(r).ID)
	if err != nil {
		writeJSON(w, fail("获取登录历史失败"))
		return
	}
	defer rows.Close()
	list := []obj{}
	for rows.Next() {
		var ip string
		var t time.Time
		if rows.Scan(&ip, &t) == nil {
			list = append(list, obj{"ip": ip, "time": isoTime(t)})
		}
	}
	writeJSON(w, obj{"success": true, "historyIp": list})
}

func (a *App) setPassword(w http.ResponseWriter, r *http.Request, uid int64, password string) {
	ctx := r.Context()
	if !passwordRe.MatchString(password) {
		writeJSON(w, fail("密码只能包含字母、数字和._-，长度6-18"))
		return
	}
	hash, err := hashPassword(password)
	if err != nil {
		writeJSON(w, fail("服务器错误"))
		return
	}
	if _, err := a.db.Exec(ctx, `UPDATE members SET password_hash=$2 WHERE id=$1`, uid, hash); err != nil {
		writeJSON(w, fail("修改失败"))
		return
	}
	keep := ""
	if c, err := r.Cookie(sessionCookie); err == nil {
		keep = c.Value
	}
	a.destroyOtherSessions(ctx, uid, keep)
	w.Header().Set("x-security-token", randToken(16)+"."+randToken(24))
	w.Header().Set("x-csrf-token", randHex(16))
	writeJSON(w, ok(nil))
}

func (a *App) apiChangePassword(w http.ResponseWriter, r *http.Request) {
	me := currentUser(r)
	var body struct {
		OldPassword string `json:"oldPassword"`
		Password    string `json:"password"`
	}
	if decodeJSON(r, &body) != nil {
		writeJSON(w, fail("请求格式错误"))
		return
	}
	if !a.rateLimit(r.Context(), "pwd:"+itoa(me.ID), 10, time.Hour) {
		writeJSON(w, fail("尝试次数过多，请稍后再试"))
		return
	}
	if !checkPassword(me.PasswordHash, body.OldPassword) {
		writeJSON(w, fail("原密码错误"))
		return
	}
	a.setPassword(w, r, me.ID, body.Password)
}

func (a *App) apiChangePasswordByEmail(w http.ResponseWriter, r *http.Request) {
	me := currentUser(r)
	var body struct {
		Password string `json:"password"`
		Captcha  string `json:"captcha"`
	}
	if decodeJSON(r, &body) != nil {
		writeJSON(w, fail("请求格式错误"))
		return
	}
	if me.Email == nil || !a.checkEmailCode(r.Context(), "password", *me.Email, body.Captcha) {
		writeJSON(w, fail("验证码错误或已过期"))
		return
	}
	a.setPassword(w, r, me.ID, body.Password)
}

func (a *App) apiSmsUnavailable(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, fail("短信验证API暂不可用"))
}

func (a *App) apiOtpStatus(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, obj{"success": true, "enabled": currentUser(r).OTPEnabled})
}

func (a *App) apiOtp(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	me := currentUser(r)
	var body struct {
		Action   string `json:"action"`
		Password string `json:"password"`
	}
	if decodeJSON(r, &body) != nil {
		writeJSON(w, fail("请求格式错误"))
		return
	}
	if !checkPassword(me.PasswordHash, body.Password) {
		writeJSON(w, fail("密码错误"))
		return
	}
	switch body.Action {
	case "create":
		key, err := totp.Generate(totp.GenerateOpts{Issuer: a.cfg.SiteName, AccountName: me.Name})
		if err != nil {
			writeJSON(w, fail("生成失败"))
			return
		}
		if _, err := a.db.Exec(ctx, `UPDATE members SET otp_secret=$2, otp_enabled=true WHERE id=$1`, me.ID, key.Secret()); err != nil {
			writeJSON(w, fail("保存失败"))
			return
		}
		writeJSON(w, obj{"success": true, "secret": key.Secret(), "uri": key.URL()})
	case "remove":
		a.db.Exec(ctx, `UPDATE members SET otp_secret=NULL, otp_enabled=false WHERE id=$1`, me.ID)
		writeJSON(w, ok(nil))
	default:
		writeJSON(w, fail("未知操作"))
	}
}

func (a *App) apiChangeEmail(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	me := currentUser(r)
	var body struct {
		Email    string `json:"email"`
		Password string `json:"password"`
		Captcha  string `json:"captcha"`
	}
	if decodeJSON(r, &body) != nil {
		writeJSON(w, fail("请求格式错误"))
		return
	}
	email := strings.ToLower(strings.TrimSpace(body.Email))
	if !checkPassword(me.PasswordHash, body.Password) {
		writeJSON(w, fail("密码错误"))
		return
	}
	if !a.checkEmailCode(ctx, "email", email, body.Captcha) {
		writeJSON(w, fail("验证码错误或已过期"))
		return
	}
	if _, err := a.db.Exec(ctx, `UPDATE members SET email=$2 WHERE id=$1`, me.ID, email); err != nil {
		writeJSON(w, fail("该邮箱已被使用"))
		return
	}
	writeJSON(w, ok(nil))
}

// ---- telegram -----------------------------------------------------------

func (a *App) apiTelegramBotID(w http.ResponseWriter, r *http.Request) {
	if a.cfg.TelegramBotID == "" {
		writeJSON(w, fail("未配置Telegram机器人"))
		return
	}
	writeJSON(w, obj{"success": true, "botId": a.cfg.TelegramBotID})
}

func (a *App) apiTelegramInfo(w http.ResponseWriter, r *http.Request) {
	var detail []byte
	err := a.db.QueryRow(r.Context(), `SELECT telegram_detail FROM members WHERE id=$1 AND telegram_id IS NOT NULL`, currentUser(r).ID).Scan(&detail)
	if err != nil || detail == nil {
		writeJSON(w, fail("获取telegram信息失败"))
		return
	}
	writeJSON(w, obj{"success": true, "telegramDetail": json.RawMessage(detail)})
}

func (a *App) apiBindTelegram(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if a.cfg.TelegramBotToken == "" {
		writeJSON(w, fail("未配置Telegram机器人"))
		return
	}
	var data map[string]any
	if decodeJSON(r, &data) != nil {
		writeJSON(w, fail("绑定失败"))
		return
	}
	hash, _ := data["hash"].(string)
	var keys []string
	for k := range data {
		if k != "hash" {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	var lines []string
	for _, k := range keys {
		lines = append(lines, k+"="+fmt.Sprint(data[k]))
	}
	secret := sha256.Sum256([]byte(a.cfg.TelegramBotToken))
	mac := hmac.New(sha256.New, secret[:])
	mac.Write([]byte(strings.Join(lines, "\n")))
	if !hmac.Equal([]byte(hex.EncodeToString(mac.Sum(nil))), []byte(hash)) {
		writeJSON(w, fail("Telegram数据校验失败"))
		return
	}
	authDate, _ := strconv.ParseInt(fmt.Sprint(data["auth_date"]), 10, 64)
	if time.Since(time.Unix(authDate, 0)) > 24*time.Hour {
		writeJSON(w, fail("Telegram授权已过期"))
		return
	}
	tgID, err := strconv.ParseInt(fmt.Sprint(data["id"]), 10, 64)
	if err != nil {
		writeJSON(w, fail("绑定失败"))
		return
	}
	delete(data, "hash")
	detail, _ := json.Marshal(data)
	if _, err := a.db.Exec(ctx, `UPDATE members SET telegram_id=$2, telegram_detail=$3 WHERE id=$1`, currentUser(r).ID, tgID, detail); err != nil {
		writeJSON(w, fail("该Telegram账号已绑定其他用户"))
		return
	}
	writeJSON(w, ok(nil))
}

func (a *App) apiUnbindTelegram(w http.ResponseWriter, r *http.Request) {
	a.db.Exec(r.Context(), `UPDATE members SET telegram_id=NULL, telegram_detail=NULL WHERE id=$1`, currentUser(r).ID)
	writeJSON(w, ok(nil))
}

// ---- coin ledger --------------------------------------------------------

func (a *App) apiCredit(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	page, err := strconv.Atoi(chi.URLParam(r, "page"))
	if err != nil || page < 1 {
		page = 1
	}
	if page > 100 {
		writeJSON(w, fail("页码超出范围"))
		return
	}
	me := currentUser(r)
	var total int
	a.db.QueryRow(ctx, `SELECT count(*) FROM coin_logs WHERE member_id=$1`, me.ID).Scan(&total)
	rows, err := a.db.Query(ctx, `SELECT diff, balance, reason, created_at FROM coin_logs WHERE member_id=$1 ORDER BY id DESC LIMIT 20 OFFSET $2`,
		me.ID, (page-1)*20)
	if err != nil {
		writeJSON(w, fail("获取失败"))
		return
	}
	defer rows.Close()
	data := [][]any{}
	for rows.Next() {
		var diff, bal int
		var reason string
		var t time.Time
		if rows.Scan(&diff, &bal, &reason, &t) == nil {
			data = append(data, []any{diff, bal, reason, isoTime(t)})
		}
	}
	writeJSON(w, obj{"success": true, "data": data, "total": total})
}

func b64(s string) string { return base64.StdEncoding.EncodeToString([]byte(s)) }
