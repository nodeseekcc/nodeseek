package app

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

var errInsufficient = errors.New("鸡腿不足")
var errInsufficientStardust = errors.New("星辰不足")

const (
	maxPostBonus    = 4
	maxCommentBonus = 20
	maxFreeLike     = 1
	postBonus       = 5
	commentBonus    = 1
	likeCost        = 1
	dislikeCost     = 2
	pinCost         = 5
	privateFee      = 10
	inviteCoinCost  = 1000
)

// addCoin changes a member's coin balance inside tx and writes the ledger.
// Negative changes fail with errInsufficient when the balance would go below 0
// and mustCover is set.
func addCoin(ctx context.Context, tx pgx.Tx, uid int64, diff int, reason string, mustCover bool) (int, error) {
	var bal int
	var err error
	if diff < 0 && mustCover {
		err = tx.QueryRow(ctx, `UPDATE members SET coin=coin+$2 WHERE id=$1 AND coin+$2>=0 RETURNING coin`, uid, diff).Scan(&bal)
		if errors.Is(err, pgx.ErrNoRows) {
			return 0, errInsufficient
		}
	} else {
		err = tx.QueryRow(ctx, `UPDATE members SET coin=coin+$2 WHERE id=$1 RETURNING coin`, uid, diff).Scan(&bal)
	}
	if err != nil {
		return 0, err
	}
	_, err = tx.Exec(ctx, `INSERT INTO coin_logs (member_id, diff, balance, reason) VALUES ($1,$2,$3,$4)`, uid, diff, bal, reason)
	return bal, err
}

func addStardust(ctx context.Context, tx pgx.Tx, uid, peer int64, typ string, diff int, refID int64, commentID *int64) (int, error) {
	var bal int
	var err error
	if diff < 0 {
		err = tx.QueryRow(ctx, `UPDATE members SET stardust=stardust+$2 WHERE id=$1 AND stardust+$2>=0 RETURNING stardust`, uid, diff).Scan(&bal)
		if errors.Is(err, pgx.ErrNoRows) {
			return 0, errInsufficientStardust
		}
	} else {
		err = tx.QueryRow(ctx, `UPDATE members SET stardust=stardust+$2 WHERE id=$1 RETURNING stardust`, uid, diff).Scan(&bal)
	}
	if err != nil {
		return 0, err
	}
	_, err = tx.Exec(ctx, `INSERT INTO stardust_logs (member_id, peer_id, type, diff, result, ref_id, comment_id)
		VALUES ($1,$2,$3,$4,$5,$6,$7)`, uid, peer, typ, diff, bal, refID, commentID)
	return bal, err
}

// ---- per-day counters (Redis, reset at Asia/Shanghai midnight) ----------

func dailyKey(kind string, uid int64) string {
	return "daily:" + cstDateKey(time.Now()) + ":" + kind + ":" + itoa(uid)
}

func (a *App) dailyGet(ctx context.Context, kind string, uid int64) int {
	n, _ := a.rdb.Get(ctx, dailyKey(kind, uid)).Int()
	return n
}

// dailyTake increments a counter and reports whether it stayed within max.
// When it did not, the increment is undone.
func (a *App) dailyTake(ctx context.Context, kind string, uid int64, max int) bool {
	k := dailyKey(kind, uid)
	n, err := a.rdb.Incr(ctx, k).Result()
	if err != nil {
		return false
	}
	if n == 1 {
		a.rdb.Expire(ctx, k, 48*time.Hour)
	}
	if int(n) > max {
		a.rdb.Decr(ctx, k)
		return false
	}
	return true
}

func (a *App) dailyGiveBack(ctx context.Context, kind string, uid int64) {
	a.rdb.Decr(ctx, dailyKey(kind, uid))
}

func (a *App) withTx(ctx context.Context, fn func(pgx.Tx) error) error {
	tx, err := a.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if err := fn(tx); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
