package app

import (
	"bytes"
	"crypto/sha256"
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"image"
	"image/color"
	_ "image/gif"
	_ "image/jpeg"
	"image/png"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"golang.org/x/image/draw"
)

// ---- avatars ------------------------------------------------------------

// defaultAvatar renders a deterministic 5x5 identicon for a member id.
func defaultAvatar(uid int64) []byte {
	sum := sha256.Sum256([]byte("nodeseek-avatar-" + itoa(uid)))
	fg := color.RGBA{sum[0]/2 + 60, sum[1]/2 + 60, sum[2]/2 + 60, 255}
	bg := color.RGBA{240, 240, 240, 255}
	const size, cell = 100, 16
	img := image.NewRGBA(image.Rect(0, 0, size, size))
	draw.Draw(img, img.Bounds(), &image.Uniform{bg}, image.Point{}, draw.Src)
	off := (size - cell*5) / 2
	for y := 0; y < 5; y++ {
		for x := 0; x < 3; x++ {
			if sum[3+y*3+x]%2 == 0 {
				for _, xx := range []int{x, 4 - x} {
					r := image.Rect(off+xx*cell, off+y*cell, off+(xx+1)*cell, off+(y+1)*cell)
					draw.Draw(img, r, &image.Uniform{fg}, image.Point{}, draw.Src)
				}
			}
		}
	}
	var buf bytes.Buffer
	png.Encode(&buf, img)
	return buf.Bytes()
}

func (a *App) avatar(w http.ResponseWriter, r *http.Request) {
	file := chi.URLParam(r, "file")
	uid, err := strconv.ParseInt(strings.TrimSuffix(file, ".png"), 10, 64)
	if err != nil || !strings.HasSuffix(file, ".png") {
		http.NotFound(w, r)
		return
	}
	var data []byte
	var updated time.Time
	err = a.db.QueryRow(r.Context(), `SELECT data, updated_at FROM avatars WHERE member_id=$1`, uid).Scan(&data, &updated)
	if errors.Is(err, pgx.ErrNoRows) {
		data = defaultAvatar(uid)
	} else if err != nil {
		http.Error(w, "error", 500)
		return
	}
	sum := sha1.Sum(data)
	etag := `"` + hex.EncodeToString(sum[:8]) + `"`
	w.Header().Set("ETag", etag)
	w.Header().Set("Cache-Control", "public, max-age=0, must-revalidate")
	w.Header().Set("Content-Type", "image/png")
	if r.Header.Get("If-None-Match") == etag {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	w.Write(data)
}

func (a *App) apiAvatarUpload(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	me := currentUser(r)
	if !a.rateLimit(ctx, "avatar:"+itoa(me.ID), 1, time.Minute) {
		writeJSONStatus(w, 429, fail("上传时间最短间隔为一分钟"))
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4<<20)
	if err := r.ParseMultipartForm(4 << 20); err != nil {
		writeJSONStatus(w, 400, fail("图片上传失败"))
		return
	}
	f, _, err := r.FormFile("img")
	if err != nil {
		writeJSONStatus(w, 400, fail("缺少图片"))
		return
	}
	defer f.Close()
	raw, _ := io.ReadAll(f)
	src, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		writeJSONStatus(w, 400, fail("图片格式错误"))
		return
	}
	// normalise to a 100x100 PNG (re-encoding also strips any payload)
	dst := image.NewRGBA(image.Rect(0, 0, 100, 100))
	draw.CatmullRom.Scale(dst, dst.Bounds(), src, src.Bounds(), draw.Over, nil)
	var buf bytes.Buffer
	png.Encode(&buf, dst)
	_, err = a.db.Exec(ctx, `INSERT INTO avatars (member_id, data, updated_at) VALUES ($1,$2,now())
		ON CONFLICT (member_id) DO UPDATE SET data=EXCLUDED.data, updated_at=now()`, me.ID, buf.Bytes())
	if err != nil {
		writeJSONStatus(w, 500, fail("图片上传失败"))
		return
	}
	writeJSON(w, ok(nil))
}

// ---- invites ------------------------------------------------------------

func (a *App) apiInviteNecessary(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, obj{"success": true, "necessary": a.inviteRequired(r.Context())})
}

func (a *App) apiInviteConfig(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, obj{"success": true, "payment": obj{
		"coin":     obj{"cost": inviteCoinCost, "enabled": true},
		"stardust": obj{"cost": 100, "enabled": false},
	}})
}

func (a *App) apiInviteList(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	me := currentUser(r)
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	if page < 1 {
		page = 1
	}
	var total int
	a.db.QueryRow(ctx, `SELECT count(*) FROM invite_codes WHERE member_id=$1`, me.ID).Scan(&total)
	rows, err := a.db.Query(ctx, `SELECT code, used_by IS NOT NULL, created_at FROM invite_codes WHERE member_id=$1
		ORDER BY created_at DESC LIMIT 50 OFFSET $2`, me.ID, (page-1)*50)
	if err != nil {
		writeJSON(w, fail("获取失败"))
		return
	}
	defer rows.Close()
	list := []obj{}
	for rows.Next() {
		var code string
		var used bool
		var t time.Time
		if rows.Scan(&code, &used, &t) == nil {
			list = append(list, obj{"code": code, "applied": boolInt(used), "created_at": isoTime(t)})
		}
	}
	writeJSON(w, obj{"success": true, "data": list, "total": total})
}

func (a *App) apiInviteBuy(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	me := currentUser(r)
	var body struct {
		Payment string `json:"payment"`
	}
	if decodeJSON(r, &body) != nil {
		writeJSON(w, fail("请求格式错误"))
		return
	}
	if body.Payment != "coin" {
		writeJSON(w, fail("该支付方式暂不可用"))
		return
	}
	var bal int
	err := a.withTx(ctx, func(tx pgx.Tx) error {
		var err error
		bal, err = addCoin(ctx, tx, me.ID, -inviteCoinCost, "购买邀请码", true)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO invite_codes (code, member_id) VALUES ($1,$2)`, strings.ToUpper(randHex(8)), me.ID)
		return err
	})
	if errors.Is(err, errInsufficient) {
		writeJSON(w, fail("鸡腿不足"))
		return
	} else if err != nil {
		writeJSON(w, fail("购买失败"))
		return
	}
	writeJSON(w, obj{"success": true, "coin": bal})
}

// ---- follow -------------------------------------------------------------

func (a *App) apiFansAdd(w http.ResponseWriter, r *http.Request) { a.follow(w, r, true) }
func (a *App) apiFansDel(w http.ResponseWriter, r *http.Request) { a.follow(w, r, false) }

func (a *App) follow(w http.ResponseWriter, r *http.Request, add bool) {
	ctx := r.Context()
	me := currentUser(r)
	var body struct {
		ID flexInt `json:"followed_member_id"`
	}
	if decodeJSON(r, &body) != nil || !body.ID.Valid {
		writeJSON(w, fail("参数错误"))
		return
	}
	target := body.ID.V
	if target == me.ID {
		writeJSON(w, fail("不能关注自己"))
		return
	}
	err := a.withTx(ctx, func(tx pgx.Tx) error {
		var exists bool
		if tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM members WHERE id=$1)`, target).Scan(&exists); !exists {
			return errors.New("用户不存在")
		}
		if add {
			tag, err := tx.Exec(ctx, `INSERT INTO follows (follower_id, followee_id) VALUES ($1,$2) ON CONFLICT DO NOTHING`, me.ID, target)
			if err != nil {
				return err
			}
			if tag.RowsAffected() == 0 {
				return errors.New("已经关注过了")
			}
			tx.Exec(ctx, `UPDATE members SET n_follows=n_follows+1 WHERE id=$1`, me.ID)
			tx.Exec(ctx, `UPDATE members SET n_fans=n_fans+1 WHERE id=$1`, target)
			return nil
		}
		tag, err := tx.Exec(ctx, `DELETE FROM follows WHERE follower_id=$1 AND followee_id=$2`, me.ID, target)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return errors.New("尚未关注该用户")
		}
		tx.Exec(ctx, `UPDATE members SET n_follows=GREATEST(n_follows-1,0) WHERE id=$1`, me.ID)
		tx.Exec(ctx, `UPDATE members SET n_fans=GREATEST(n_fans-1,0) WHERE id=$1`, target)
		return nil
	})
	if err != nil {
		writeJSON(w, fail(err.Error()))
		return
	}
	writeJSON(w, ok(nil))
}

func (a *App) apiFansList(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	me := currentUser(r)
	var sql string
	switch chi.URLParam(r, "type") {
	case "follow":
		sql = `SELECT followee_id FROM follows WHERE follower_id=$1 ORDER BY created_at DESC LIMIT 1000`
	case "fans":
		sql = `SELECT follower_id FROM follows WHERE followee_id=$1 ORDER BY created_at DESC LIMIT 1000`
	default:
		writeJSONStatus(w, 404, fail("Wrong Type"))
		return
	}
	rows, err := a.db.Query(ctx, sql, me.ID)
	if err != nil {
		writeJSON(w, fail("获取失败"))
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
			list = append(list, publicUser(m, a.isFollowing(ctx, me, id)))
		}
	}
	writeJSON(w, obj{"success": true, "memberList": list})
}
