package app

import (
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"log"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func (a *App) runNodeSeek(ctx context.Context) {
	for ctx.Err() == nil {
		wait := a.cfg.NodeSeekInterval
		if err := a.nsCycle(ctx, 2*time.Second); err != nil && ctx.Err() == nil {
			log.Printf("NodeSeek sync: %v", err)
			if errors.Is(err, nsHTTPError(403)) || errors.Is(err, nsHTTPError(429)) {
				wait = max(wait, 15*time.Minute)
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
	}
}

func (a *App) nsCycle(ctx context.Context, delay time.Duration) error {
	// Hold the lock on a dedicated connection across network calls, never
	// inside a long-running SQL transaction.
	conn, err := a.db.Acquire(ctx)
	if err != nil {
		return err
	}
	defer conn.Release()
	var locked bool
	if err = conn.QueryRow(ctx, "SELECT pg_try_advisory_lock(87342002)").Scan(&locked); err != nil || !locked {
		return err
	}
	defer func() {
		if _, err := conn.Exec(context.Background(), "SELECT pg_advisory_unlock(87342002)"); err != nil {
			conn.Conn().Close(context.Background())
		}
	}()
	get := func(path string) ([]byte, error) {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(delay):
		}
		return a.nsGet(ctx, path)
	}
	if err := a.nsDiscover(ctx, conn, get); err != nil {
		if errors.Is(err, nsHTTPError(403)) {
			if feedErr := a.nsQueueFeed(ctx); feedErr != nil {
				log.Printf("NodeSeek RSS: %v", feedErr)
			}
		}
		return err
	}
	return a.nsProcessQueue(ctx, conn, get)
}

// The official RSS feed identifies topics but has neither stable author
// UIDs nor complete replies. Keep the IDs for later without publishing
// incomplete content or guessing account ownership from a display name.
func (a *App) nsQueueFeed(ctx context.Context) error {
	const key = "ns:feed:cached"
	if a.rdb.Exists(ctx, key).Val() > 0 {
		return nil
	}
	b, err := a.nsRequest(ctx, "https://rss.nodeseek.com/")
	if err != nil {
		return err
	}
	var feed struct {
		TTL   int `xml:"channel>ttl"`
		Items []struct {
			ID   int64  `xml:"guid"`
			Link string `xml:"link"`
		} `xml:"channel>item"`
	}
	if err = xml.Unmarshal(b, &feed); err != nil {
		return err
	}
	var ids []int64
	for _, item := range feed.Items {
		if item.ID > 0 && item.Link == nsOrigin+"/post-"+itoa(item.ID)+"-1" {
			ids = append(ids, item.ID)
		}
	}
	if len(ids) == 0 {
		return errors.New("no public topic IDs in RSS")
	}
	res, err := a.db.Exec(ctx, `INSERT INTO ns_queue(remote_id,activity)
		SELECT unnest($1::bigint[]),'rss' ON CONFLICT DO NOTHING`, ids)
	if err != nil {
		return err
	}
	log.Printf("NodeSeek RSS: queued %d new topics pending public detail access", res.RowsAffected())
	return a.rdb.Set(ctx, key, 1, time.Duration(min(1440, max(15, feed.TTL)))*time.Minute).Err()
}

type nsFetch func(string) ([]byte, error)

func (a *App) nsDiscover(ctx context.Context, conn *pgxpool.Conn, get nsFetch) error {
	var high int64
	var resume int
	if err := conn.QueryRow(ctx, `SELECT boundary,resume_page FROM ns_scan`).Scan(&high, &resume); err != nil {
		return err
	}
	var topics []nsListing
	page := 1
	for i := 0; i < 5; i++ {
		path := "/?sortBy=postTime"
		if page > 1 {
			path = "/page-" + itoa(page) + "?sortBy=postTime"
		}
		b, err := get(path)
		if page > 1 && errors.Is(err, nsHTTPError(404)) {
			page = 1
			break
		}
		if err != nil {
			return err
		}
		items, err := parseNSList(b)
		if err != nil {
			return err
		}
		topics = append(topics, items...)
		if high == 0 || items[len(items)-1].id <= high {
			page = 1
			break
		}
		page = max(page+1, resume)
	}
	if err := a.withTx(ctx, func(tx pgx.Tx) error {
		for _, item := range topics {
			if _, err := tx.Exec(ctx, `INSERT INTO ns_queue(remote_id,activity) VALUES($1,$2)
				ON CONFLICT(remote_id) DO UPDATE SET activity=excluded.activity,due=now(),refresh=false
				WHERE ns_queue.activity<>excluded.activity`, item.id, item.activity); err != nil {
				return err
			}
		}
		_, err := tx.Exec(ctx, `UPDATE ns_scan SET resume_page=$1,
			boundary=CASE WHEN $1=1 THEN (SELECT max(remote_id) FROM ns_queue) ELSE boundary END`, page)
		return err
	}); err != nil {
		return err
	}

	// The reply feed only wakes threads previously seen on the new-topic feed.
	b, err := get("/?sortBy=replyTime")
	if err != nil && !errors.Is(err, nsHTTPError(404)) {
		return err
	}
	recent, err := parseNSList(b)
	if err != nil {
		log.Printf("NodeSeek reply feed: %v", err)
	}
	for _, item := range recent {
		if _, err = conn.Exec(ctx, `UPDATE ns_queue SET activity=$2,due=now(),refresh=false WHERE remote_id=$1 AND activity<>$2`, item.id, item.activity); err != nil {
			return err
		}
	}
	return nil
}

func (a *App) nsProcessQueue(ctx context.Context, conn *pgxpool.Conn, get nsFetch) error {
	// Keep the hourly safety sweep bounded as the archive grows. Leave
	// room for newly discovered topics and actively changing threads.
	rows, err := conn.Query(ctx, `WITH due AS NOT MATERIALIZED (
		SELECT q.remote_id,q.page,q.refresh,q.due FROM ns_queue q
		LEFT JOIN posts p ON p.ns_post_id=q.remote_id
		WHERE q.due<=now() AND NOT coalesce(p.deleted OR p.locked,false)
	)
	(SELECT remote_id,page FROM due WHERE NOT refresh ORDER BY due,remote_id LIMIT 30)
	UNION ALL
	(SELECT remote_id,page FROM due WHERE refresh ORDER BY due,remote_id LIMIT 3)`)
	if err != nil {
		return err
	}
	jobs, err := pgx.CollectRows(rows, pgx.RowToStructByPos[struct {
		ID   int64
		Page int
	}])
	if err != nil {
		return err
	}
	for _, j := range jobs {
		b, err := get(fmt.Sprintf("/post-%d-%d", j.ID, j.Page))
		next, wait := j.Page, 3600
		if err == nil {
			var p nsThread
			p, err = parseNSThread(b, j.ID, j.Page)
			if err == nil {
				err = a.storeNSThread(ctx, p)
				if err == nil && j.Page < p.Pages {
					next++
					wait = 0
				}
			}
		}
		if err != nil {
			var status nsHTTPError
			if errors.As(err, &status) {
				if status == 429 || status >= 500 {
					return err
				}
				if status == 404 && next > 1 {
					next--
				}
			} else if b == nil {
				return err
			}
			log.Printf("NodeSeek post %d page %d: %v", j.ID, j.Page, err)
			wait = 900
		}
		if _, err := conn.Exec(ctx, `UPDATE ns_queue SET page=$2,refresh=($3::int>0),due=now()+$3::int*interval '1 second' WHERE remote_id=$1`, j.ID, next, wait); err != nil {
			return err
		}
	}
	return nil
}

// A remote id is permanent even after a claim. Name conflicts must never
// attach imported content to an unrelated local account.
func nsMember(ctx context.Context, tx pgx.Tx, remote int64, name string) (int64, error) {
	var id int64
	err := tx.QueryRow(ctx, `SELECT id FROM members WHERE ns_uid=$1`, remote).Scan(&id)
	if !errors.Is(err, pgx.ErrNoRows) {
		return id, err
	}
	for i := 0; i < 100; i++ {
		candidate := name
		if i > 0 {
			candidate += "_ns"
		}
		if i > 1 {
			candidate += itoa(i)
		}
		err = tx.QueryRow(ctx, `INSERT INTO members(name,password_hash,ns_uid) VALUES($1,'!nodeseek',$2)
			ON CONFLICT (lower(name)) DO NOTHING RETURNING id`, candidate, remote).Scan(&id)
		if !errors.Is(err, pgx.ErrNoRows) {
			return id, err
		}
	}
	return 0, errors.New("no available NodeSeek username")
}

func (a *App) storeNSThread(ctx context.Context, p nsThread) error {
	sort.SliceStable(p.Comments, func(i, j int) bool { return p.Comments[i].Floor < p.Comments[j].Floor })
	var changed bool
	err := a.withTx(ctx, func(tx pgx.Tx) error {
		var postID int64
		var next int
		var skip bool
		err := tx.QueryRow(ctx, `SELECT id,next_floor,deleted OR locked FROM posts WHERE ns_post_id=$1 FOR UPDATE`, p.ID).Scan(&postID, &next, &skip)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if skip {
			return nil
		}
		for _, c := range p.Comments {
			// A later page includes its own hot/pinned floors in order.
			if (c.Hot || c.Pined) && c.Floor > p.Page*commentsPerPage {
				continue
			}
			if c.Floor < 0 || c.ID <= 0 || c.Blocked || c.Poster.UID <= 0 || strings.TrimSpace(c.Poster.Name) == "" || len(c.Poster.Name) > 256 || strings.TrimSpace(c.Markdown) == "" {
				continue
			}
			if c.Floor == 0 && postID != 0 {
				continue
			}
			if c.Floor > 0 && postID == 0 {
				return errors.New("missing public opening post")
			}
			if postID != 0 {
				var exists bool
				if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM comments WHERE post_id=$1 AND ns_comment_id=$2)`, postID, c.ID).Scan(&exists); err != nil {
					return err
				}
				if exists {
					continue
				}
			}
			when, err := time.Parse(time.RFC3339, c.Time.CreatedDate)
			if err != nil {
				return fmt.Errorf("invalid timestamp for comment %d", c.ID)
			}
			uid, err := nsMember(ctx, tx, c.Poster.UID, c.Poster.Name)
			if err != nil {
				return err
			}
			kind, title := "comment", ""
			if c.Floor == 0 {
				kind, title = "post", strings.TrimSpace(p.Title)
				if title == "" || utf8.RuneCountInString(title) > maxTitleLen {
					return errors.New("invalid NodeSeek title")
				}
			}
			dec := a.checkWords(ctx, &Member{ID: uid}, "", kind, title, c.Markdown)
			if dec.Block != "" {
				continue
			}
			body, err := a.renderContent(dec.Content)
			if err != nil {
				return err
			}
			pending := len(dec.Review) > 0
			if c.Floor == 0 {
				err = tx.QueryRow(ctx, `INSERT INTO posts(ns_post_id,member_id,category,title,last_commenter_id,created_at,last_comment_at,pending)
					VALUES($1,$2,coalesce((SELECT key FROM categories WHERE key=$3 AND NOT admin_only AND NOT login_required),'daily'),$4,$2,$5,$5,$6)
					RETURNING id`, p.ID, uid, p.Category, title, when, pending).Scan(&postID)
				if err != nil {
					return err
				}
			}
			_, err = tx.Exec(ctx, `INSERT INTO comments(post_id,member_id,floor,ns_comment_id,markdown,html,created_at,pending,review_note)
				VALUES($1,$2,$3,$4,$5,$6,$7,$8,NULLIF($9,''))`, postID, uid, next, c.ID, dec.Content, body, when, pending, strings.Join(dec.Review, "；"))
			if err != nil {
				return err
			}
			if next == 0 {
				_, err = tx.Exec(ctx, `UPDATE members SET n_post=n_post+1 WHERE id=$1`, uid)
			} else {
				_, err = tx.Exec(ctx, `UPDATE posts SET comment_count=comment_count+1,next_floor=next_floor+1,last_floor=$2,
					last_commenter_id=CASE WHEN last_comment_at<=$3 THEN $4 ELSE last_commenter_id END,
					last_comment_at=greatest(last_comment_at,$3) WHERE id=$1`, postID, next, when, uid)
				if err == nil {
					_, err = tx.Exec(ctx, `UPDATE members SET n_comment=n_comment+1 WHERE id=$1`, uid)
				}
			}
			if err != nil {
				return err
			}
			changed = true
			next++
		}
		if postID == 0 {
			return errors.New("no readable NodeSeek post")
		}
		return nil
	})
	if err == nil && changed {
		a.invalidateStats(ctx)
		a.kickIndexer()
	}
	return err
}
