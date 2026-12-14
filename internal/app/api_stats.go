package app

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
)

func (a *App) apiReaction(kind string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		me := currentUser(r)
		var body struct {
			CommentID flexInt `json:"commentId"`
			Action    string  `json:"action"`
		}
		if decodeJSON(r, &body) != nil || !body.CommentID.Valid {
			writeJSON(w, fail("请求格式错误"))
			return
		}
		if body.Action != "" && body.Action != "add" {
			writeJSON(w, fail("不支持的操作"))
			return
		}
		cid := body.CommentID.V
		free := false
		if kind == "like" {
			free = a.dailyTake(ctx, "freelike", me.ID, maxFreeLike)
		}
		var current, coin int
		err := a.withTx(ctx, func(tx pgx.Tx) error {
			var author, postID int64
			var deleted bool
			if err := tx.QueryRow(ctx, `SELECT member_id, post_id, deleted FROM comments WHERE id=$1`, cid).Scan(&author, &postID, &deleted); err != nil || deleted {
				return uerr("评论不存在")
			}
			post, err := a.loadPost(ctx, tx, postID, false)
			if err != nil || post == nil || post.Deleted || post.hiddenFrom(me) || !canRead(me, post.Rank, post.MemberID, a.category(post.Category)) {
				return uerr("评论不存在")
			}
			if author == me.ID {
				switch kind {
				case "like":
					return uerr("不能给自己加鸡腿")
				case "dislike":
					return uerr("不能反对自己")
				default:
					return uerr("不能给自己点赞")
				}
			}
			tag, err := tx.Exec(ctx, `INSERT INTO comment_reactions (comment_id, member_id, kind) VALUES ($1,$2,$3) ON CONFLICT DO NOTHING`, cid, me.ID, kind)
			if err != nil {
				return err
			}
			if tag.RowsAffected() == 0 {
				switch kind {
				case "like":
					return uerr("已经进行过加鸡腿操作")
				case "dislike":
					return uerr("已经进行过反对操作")
				default:
					return uerr("已经点过赞了")
				}
			}
			coin = me.Coin
			switch kind {
			case "like":
				if !free {
					if coin, err = addCoin(ctx, tx, me.ID, -likeCost, fmt.Sprintf("投喂鸡腿(评论%d)", cid), true); err != nil {
						return err
					}
				}
				if _, err := addCoin(ctx, tx, author, likeCost, fmt.Sprintf("收到投喂(评论%d)", cid), false); err != nil {
					return err
				}
				err = tx.QueryRow(ctx, `UPDATE comments SET like_count=like_count+1 WHERE id=$1 RETURNING like_count`, cid).Scan(&current)
			case "dislike":
				if coin, err = addCoin(ctx, tx, me.ID, -dislikeCost, fmt.Sprintf("反对评论%d", cid), true); err != nil {
					return err
				}
				err = tx.QueryRow(ctx, `UPDATE comments SET dislike_count=dislike_count+1 WHERE id=$1 RETURNING dislike_count`, cid).Scan(&current)
			case "upvote":
				if err = tx.QueryRow(ctx, `UPDATE comments SET upvote_count=upvote_count+1 WHERE id=$1 RETURNING upvote_count`, cid).Scan(&current); err != nil {
					return err
				}
				c := cid
				_, err = addStardust(ctx, tx, author, me.ID, "upvote", 1, 10, &c)
			}
			return err
		})
		if err != nil {
			if free {
				a.dailyGiveBack(ctx, "freelike", me.ID)
			}
			writeJSON(w, fail(errMessage(err, "操作失败")))
			return
		}
		writeJSON(w, obj{"success": true, "current": current, "coin": coin})
	}
}

func (a *App) apiCollection(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	me := currentUser(r)
	var body struct {
		PostID flexInt `json:"postId"`
		Action string  `json:"action"`
	}
	if decodeJSON(r, &body) != nil || !body.PostID.Valid {
		writeJSON(w, fail("请求格式错误"))
		return
	}
	var postCount, userCount int
	err := a.withTx(ctx, func(tx pgx.Tx) error {
		post, err := a.loadPost(ctx, tx, body.PostID.V, true)
		if err != nil || post == nil || post.Deleted {
			return uerr("帖子不存在")
		}
		switch body.Action {
		case "add":
			if post.hiddenFrom(me) || !canRead(me, post.Rank, post.MemberID, a.category(post.Category)) {
				return uerr("帖子不存在")
			}
			tag, err := tx.Exec(ctx, `INSERT INTO collections (member_id, post_id) VALUES ($1,$2) ON CONFLICT DO NOTHING`, me.ID, post.ID)
			if err != nil {
				return err
			}
			if tag.RowsAffected() == 0 {
				return uerr("已经收藏过了")
			}
			tx.Exec(ctx, `UPDATE posts SET collection_count=collection_count+1 WHERE id=$1`, post.ID)
			tx.Exec(ctx, `UPDATE members SET n_collection=n_collection+1 WHERE id=$1`, me.ID)
		case "remove":
			tag, err := tx.Exec(ctx, `DELETE FROM collections WHERE member_id=$1 AND post_id=$2`, me.ID, post.ID)
			if err != nil {
				return err
			}
			if tag.RowsAffected() == 0 {
				return uerr("尚未收藏")
			}
			tx.Exec(ctx, `UPDATE posts SET collection_count=GREATEST(collection_count-1,0) WHERE id=$1`, post.ID)
			tx.Exec(ctx, `UPDATE members SET n_collection=GREATEST(n_collection-1,0) WHERE id=$1`, me.ID)
		default:
			return uerr("未知操作")
		}
		tx.QueryRow(ctx, `SELECT collection_count FROM posts WHERE id=$1`, post.ID).Scan(&postCount)
		return tx.QueryRow(ctx, `SELECT n_collection FROM members WHERE id=$1`, me.ID).Scan(&userCount)
	})
	if err != nil {
		writeJSON(w, fail(errMessage(err, "操作失败")))
		return
	}
	msg := "added"
	if body.Action == "remove" {
		msg = "removed"
	}
	writeJSON(w, obj{"success": true, "message": msg, "postCollectionCount": postCount, "userCollectionCount": userCount})
}

type spaceCollection struct {
	PostID int64
	Title  string
	Rank   int
}

// memberCollections lists a member's saved topics, newest first.
func (a *App) memberCollections(ctx context.Context, uid int64, page, limit int) ([]spaceCollection, error) {
	rows, err := a.db.Query(ctx, `SELECT p.id, p.title, p.rank FROM collections c JOIN posts p ON p.id=c.post_id
		WHERE c.member_id=$1 AND NOT p.deleted ORDER BY c.created_at DESC LIMIT $2 OFFSET $3`, uid, limit, (page-1)*spacePageSize)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []spaceCollection{}
	for rows.Next() {
		var c spaceCollection
		if rows.Scan(&c.PostID, &c.Title, &c.Rank) == nil {
			list = append(list, c)
		}
	}
	return list, rows.Err()
}

func (a *App) apiListCollection(w http.ResponseWriter, r *http.Request) {
	page := queryInt(r, "page", 1)
	if page < 1 {
		page = 1
	}
	cs, err := a.memberCollections(r.Context(), currentUser(r).ID, page, spacePageSize)
	if err != nil {
		writeJSON(w, fail("获取失败"))
		return
	}
	list := []obj{}
	for _, c := range cs {
		list = append(list, obj{"title": c.Title, "post_id": c.PostID, "rank": c.Rank})
	}
	writeJSON(w, obj{"success": true, "collections": list})
}

// ---- progress / attendance ---------------------------------------------

func (a *App) apiProgressToday(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	me := currentUser(r)
	freeUsed := a.dailyGet(ctx, "freelike", me.ID)
	if r.URL.Query().Get("scope") == "freelike" {
		writeJSON(w, obj{"success": true, "maxFreeLike": maxFreeLike, "freeLikeUsed": freeUsed})
		return
	}
	writeJSON(w, obj{"success": true,
		"postBonusCount": a.dailyGet(ctx, "post", me.ID), "maxPostBonusCount": maxPostBonus,
		"commentBonusCount": a.dailyGet(ctx, "comment", me.ID), "maxCommentBonusCount": maxCommentBonus,
		"maxFreeLike": maxFreeLike, "freeLikeUsed": freeUsed})
}

type attendanceRow struct {
	ID         int64   `json:"id"`
	MemberID   int64   `json:"member_id"`
	DayID      int     `json:"day_id"`
	Gain       int     `json:"gain"`
	CreatedAt  string  `json:"created_at"`
	MemberName *string `json:"member_name,omitempty"`
}

func (a *App) apiAttendanceBoard(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	me := currentUser(r)
	page := queryInt(r, "page", 1)
	if page < 1 {
		page = 1
	}
	day := dayID(time.Now())
	var total int
	a.db.QueryRow(ctx, `SELECT count(*) FROM attendance WHERE day_id=$1`, day).Scan(&total)
	rows, err := a.db.Query(ctx, `SELECT a.id, a.member_id, a.day_id, a.gain, a.created_at, m.name FROM attendance a
		JOIN members m ON m.id=a.member_id WHERE a.day_id=$1 ORDER BY a.gain DESC, a.id ASC LIMIT 50 OFFSET $2`, day, (page-1)*50)
	list := []attendanceRow{}
	if err == nil {
		for rows.Next() {
			var row attendanceRow
			var t time.Time
			var name string
			if rows.Scan(&row.ID, &row.MemberID, &row.DayID, &row.Gain, &t, &name) == nil {
				row.CreatedAt, row.MemberName = isoTime(t), &name
				list = append(list, row)
			}
		}
		rows.Close()
	}
	var record *attendanceRow
	var order *int
	if me != nil {
		var row attendanceRow
		var t time.Time
		if a.db.QueryRow(ctx, `SELECT id, member_id, day_id, gain, created_at FROM attendance WHERE member_id=$1 AND day_id=$2`, me.ID, day).
			Scan(&row.ID, &row.MemberID, &row.DayID, &row.Gain, &t) == nil {
			row.CreatedAt = isoTime(t)
			record = &row
			var n int
			a.db.QueryRow(ctx, `SELECT count(*)+1 FROM attendance WHERE day_id=$1 AND (gain>$2 OR (gain=$2 AND id<$3))`, day, row.Gain, row.ID).Scan(&n)
			order = &n
		}
	}
	writeJSON(w, obj{"success": true, "list": list, "record": record, "order": order, "total": total})
}

func randomGain() int {
	// skewed towards the middle: sum of two dice in 1..7 => 2..14, clamp to >=1
	n1, _ := rand.Int(rand.Reader, big.NewInt(7))
	n2, _ := rand.Int(rand.Reader, big.NewInt(7))
	return int(n1.Int64()+n2.Int64()) + 1
}

func (a *App) apiAttendance(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	me := currentUser(r)
	gain := 5
	if r.URL.Query().Get("random") == "true" {
		gain = randomGain()
	}
	day := dayID(time.Now())
	var bal int
	err := a.withTx(ctx, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `INSERT INTO attendance (member_id, day_id, gain) VALUES ($1,$2,$3) ON CONFLICT DO NOTHING`, me.ID, day, gain)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return uerr("今日已签到")
		}
		bal, err = addCoin(ctx, tx, me.ID, gain, "签到收益", false)
		return err
	})
	if err != nil {
		var ue userErr
		if errors.As(err, &ue) {
			writeJSON(w, fail(ue.msg))
			return
		}
		writeJSON(w, fail("签到失败"))
		return
	}
	writeJSON(w, obj{"success": true, "message": fmt.Sprintf("签到成功，获得%d个鸡腿", gain), "gain": gain, "current": bal})
}
