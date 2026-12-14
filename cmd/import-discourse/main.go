// Command import-discourse copies a Discourse forum into an empty NodeSeek
// database.
//
//	import-discourse -src postgres://.../discourse_src -dst $DATABASE_URL -uploads /discourse-uploads [-reset]
//
// The source is a restored dump of the Discourse database. Users keep their
// Discourse ids and passwords (PBKDF2 hashes are verified on login and then
// re-hashed with bcrypt); topics keep their ids so /t/slug/123 can redirect to
// /post-123-1. Replies are numbered as floors in post order; small actions,
// whispers and deleted replies are skipped. Likes become upvotes, bookmarks
// become collections, two-person private messages become messages. Uploads are
// not copied: /uploads/... must be served from the Discourse uploads directory.
//
// With -reset every member, post, comment and message in the target database
// is deleted first; without it the target must not contain any member.
package main

import (
	"bytes"
	"context"
	"flag"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	"image/png"
	"log"
	"math/big"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"nodeseek/internal/db"
	"nodeseek/internal/markdown"
)

var (
	srcDSN     = flag.String("src", "", "Discourse database URL")
	dstDSN     = flag.String("dst", os.Getenv("DATABASE_URL"), "NodeSeek database URL")
	uploadsDir = flag.String("uploads", "", "Discourse uploads directory (shared/standalone/uploads), used for avatars")
	siteHost   = flag.String("host", "nodeseek.cc", "site host (absolute links to it are made relative)")
	reset      = flag.Bool("reset", false, "delete all existing members and content first")
)

// Discourse category slug → NodeSeek category key.
var categoryBySlug = map[string]string{
	"uncategorized": "daily", "general": "daily", "site-feedback": "dev", "staff": "dev",
	"tech": "tech", "info": "info", "review": "review", "trade": "trade", "carpool": "carpool",
	"promotion": "promotion", "life": "life", "ai": "ai",
}

// Discourse trust level → starting chicken legs (Lv = sqrt(coin/100)).
var coinByTrust = []int{0, 100, 400, 900, 1600}

func main() {
	flag.Parse()
	if *srcDSN == "" || *dstDSN == "" {
		log.Fatal("-src and -dst are required")
	}
	ctx := context.Background()
	src, err := pgxpool.New(ctx, *srcDSN)
	must(err)
	defer src.Close()
	dst, err := db.Open(ctx, *dstDSN) // applies the NodeSeek migrations
	must(err)
	defer dst.Close()
	md, err := markdown.New([]string{*siteHost, "www." + *siteHost}, 4)
	must(err)

	im := &importer{src: src, md: md, members: map[int64]bool{}, postFloor: map[int64]int64{}, topicPost: map[int64]int64{}}
	must(im.loadUploads(ctx))

	tx, err := dst.Begin(ctx)
	must(err)
	defer tx.Rollback(ctx)
	im.tx = tx

	var n int
	must(tx.QueryRow(ctx, `SELECT count(*) FROM members`).Scan(&n))
	if n > 0 {
		if !*reset {
			log.Fatalf("target database already has %d members; pass -reset to replace everything", n)
		}
		log.Printf("reset: deleting %d members and all content", n)
		_, err := tx.Exec(ctx, `TRUNCATE members, posts, comments, messages, notifications, legacy_post_map, legacy_category_map,
			risk_events, ai_logs, admin_logs RESTART IDENTITY CASCADE`)
		must(err)
	}

	steps := []struct {
		name string
		fn   func(context.Context) error
	}{
		{"categories", im.categories},
		{"members", im.importMembers},
		{"avatars", im.avatars},
		{"topics", im.topics},
		{"likes", im.likes},
		{"bookmarks", im.bookmarks},
		{"messages", im.messages},
		{"counters", im.counters},
	}
	for _, s := range steps {
		start := time.Now()
		if err := s.fn(ctx); err != nil {
			log.Fatalf("%s: %v", s.name, err)
		}
		log.Printf("%-10s done in %v", s.name, time.Since(start).Round(time.Millisecond))
	}
	must(tx.Commit(ctx))
	log.Print("import committed")
}

type importer struct {
	src       *pgxpool.Pool
	tx        pgx.Tx
	md        *markdown.Renderer
	uploads   map[string]string // base62 sha1 → url
	uploadURL map[int64]string  // upload id → url
	members   map[int64]bool
	adminID   int64
	catKey    map[int64]string
	catRank   map[int64]int
	postFloor map[int64]int64 // discourse post id → comment id
	topicPost map[int64]int64 // discourse topic id → post id (same id)
}

func must(err error) {
	if err != nil {
		log.Fatal(err)
	}
}

// ---- uploads -------------------------------------------------------------------

const base62Keys = "0123456789abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ"

func base62(sha1 string) string {
	n, ok := new(big.Int).SetString(sha1, 16)
	if !ok {
		return ""
	}
	if n.Sign() == 0 {
		return "0"
	}
	base := big.NewInt(62)
	var out []byte
	mod := new(big.Int)
	for n.Sign() > 0 {
		n.DivMod(n, base, mod)
		out = append([]byte{base62Keys[mod.Int64()]}, out...)
	}
	return string(out)
}

func (im *importer) loadUploads(ctx context.Context) error {
	im.uploads, im.uploadURL = map[string]string{}, map[int64]string{}
	rows, err := im.src.Query(ctx, `SELECT id, sha1, url FROM uploads WHERE sha1 IS NOT NULL`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var sha1, url string
		if err := rows.Scan(&id, &sha1, &url); err != nil {
			return err
		}
		im.uploads[base62(sha1)] = url
		im.uploadURL[id] = url
	}
	return rows.Err()
}

// ---- markdown conversion ---------------------------------------------------------

var (
	reUpload     = regexp.MustCompile(`upload://([a-zA-Z0-9]+)(\.[a-zA-Z0-9]+)?`)
	reQuote      = regexp.MustCompile(`(?s)\[quote(?:="([^",\]]*)[^\]]*")?\]\s*(.*?)\s*\[/quote\]`)
	reDetails    = regexp.MustCompile(`(?s)\[details(?:="([^"\]]*)")?[^\]]*\]\s*(.*?)\s*\[/details\]`)
	reSimpleTags = regexp.MustCompile(`(?i)\[/?(?:u|center|left|right|color(?:=[^\]]*)?|size(?:=[^\]]*)?|spoiler|blur|wrap(?:=[^\]]*)?)\]`)
	rePoll       = regexp.MustCompile(`(?i)\[/?poll[^\]]*\]`)
	reImgSize    = regexp.MustCompile(`!\[([^\]|]*)\|[^\]]*\]\(`)
	reEmoji      = regexp.MustCompile(`:([a-z0-9_+-]{2,40}):`)
)

// Discourse emoji shortcodes used on the forum.
var emoji = map[string]string{
	"smiling_face_with_three_hearts": "🥰", "face_blowing_a_kiss": "😘", "grinning_face": "😀", "face_holding_back_tears": "🥹",
	"heart_eyes": "😍", "folded_hands": "🙏", "pray": "🙏", "star_struck": "🤩", "sob": "😭", "saluting_face": "🫡", "grin": "😁",
	"trophy": "🏆", "pleading_face": "🥺", "sparkling_heart": "💖", "backhand_index_pointing_right": "👉",
	"backhand_index_pointing_left": "👈", "+1": "👍", "thumbsup": "👍", "-1": "👎", "thumbsdown": "👎", "joy": "😂", "smiley": "😃",
	"rofl": "🤣", "grinning_face_with_smiling_eyes": "😄", "smile": "😄", "sweat_smile": "😅", "laughing": "😆", "thinking": "🤔",
	"clap": "👏", "smiling_face_with_tear": "🥲", "heart": "❤️", "globe_with_meridians": "🌐", "satellite_antenna": "📡",
	"kissing_face_with_closed_eyes": "😚", "mobile_phone": "📱", "sunglasses": "😎", "sparkles": "✨", "hugs": "🤗",
	"handshake": "🤝", "beating_heart": "💓", "slightly_smiling_face": "🙂", "slight_smile": "🙂", "melting_face": "🫠",
	"face_savoring_food": "😋", "wave": "👋", "herb": "🌿", "wink": "😉", "tada": "🎉", "information_source": "ℹ️",
	"ok_hand": "👌", "open_mouth": "😮", "blue_car": "🚙", "cry": "😢", "face_with_monocle": "🧐", "bow": "🙇",
	"white_check_mark": "✅", "sleepy_face": "😪", "fire": "🔥", "rocket": "🚀", "eyes": "👀", "laughing_face": "😆",
	"rolling_on_the_floor_laughing": "🤣", "partying_face": "🥳", "upside_down_face": "🙃", "money_mouth_face": "🤑",
}

func replaceEmoji(s string) string {
	return reEmoji.ReplaceAllStringFunc(s, func(m string) string {
		if e, ok := emoji[m[1:len(m)-1]]; ok {
			return e
		}
		return m
	})
}

func (im *importer) convert(raw string) string {
	s := strings.ReplaceAll(raw, "\r\n", "\n")
	s = reUpload.ReplaceAllStringFunc(s, func(m string) string {
		sub := reUpload.FindStringSubmatch(m)
		if u, ok := im.uploads[sub[1]]; ok {
			return u
		}
		return m
	})
	s = reImgSize.ReplaceAllString(s, "![$1](")
	// quotes may nest: replace innermost first
	for i := 0; i < 5 && reQuote.MatchString(s); i++ {
		s = reQuote.ReplaceAllStringFunc(s, func(m string) string {
			sub := reQuote.FindStringSubmatch(m)
			body := sub[2]
			if sub[1] != "" {
				body = "**" + sub[1] + "：**\n" + body
			}
			return "\n" + blockquote(body) + "\n"
		})
	}
	s = reDetails.ReplaceAllStringFunc(s, func(m string) string {
		sub := reDetails.FindStringSubmatch(m)
		title := sub[1]
		if title == "" {
			title = "详情"
		}
		return "\n" + blockquote("**"+title+"**\n\n"+sub[2]) + "\n"
	})
	s = strings.NewReplacer("[b]", "**", "[/b]", "**", "[i]", "*", "[/i]", "*", "[s]", "~~", "[/s]", "~~",
		"[B]", "**", "[/B]", "**", "[I]", "*", "[/I]", "*", "[S]", "~~", "[/S]", "~~").Replace(s)
	s = reSimpleTags.ReplaceAllString(s, "")
	s = rePoll.ReplaceAllString(s, "")
	s = replaceEmoji(s)
	return strings.TrimSpace(s)
}

func blockquote(s string) string {
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		lines[i] = "> " + l
	}
	return strings.Join(lines, "\n")
}

func (im *importer) render(md string) string {
	html, err := im.md.Render(md)
	if err != nil {
		return "<p>" + strings.ReplaceAll(md, "<", "&lt;") + "</p>"
	}
	return html
}

// ---- steps ------------------------------------------------------------------------

func (im *importer) categories(ctx context.Context) error {
	if _, err := im.tx.Exec(ctx, `INSERT INTO categories (key, cn_text, icon, description, show_in_nav, sort)
		VALUES ('ai', 'AI', 'creative', '人工智能相关的讨论与分享', TRUE, 8) ON CONFLICT (key) DO NOTHING`); err != nil {
		return err
	}
	restricted := map[int64]bool{}
	rows, err := im.src.Query(ctx, `SELECT DISTINCT cg.category_id FROM category_groups cg JOIN groups g ON g.id=cg.group_id WHERE g.name <> 'everyone'`)
	if err != nil {
		return err
	}
	for rows.Next() {
		var id int64
		rows.Scan(&id)
		restricted[id] = true
	}
	rows.Close()

	im.catKey, im.catRank = map[int64]string{}, map[int64]int{}
	rows, err = im.src.Query(ctx, `SELECT id, name, COALESCE(slug,''), parent_category_id FROM categories ORDER BY id`)
	if err != nil {
		return err
	}
	type cat struct {
		id     int64
		name   string
		slug   string
		parent *int64
	}
	var cats []cat
	for rows.Next() {
		var c cat
		if err := rows.Scan(&c.id, &c.name, &c.slug, &c.parent); err != nil {
			return err
		}
		cats = append(cats, c)
	}
	rows.Close()
	for _, c := range cats {
		slug := strings.ToLower(c.slug)
		if slug == "" {
			slug = strings.ToLower(c.name)
		}
		key, ok := categoryBySlug[slug]
		if !ok && c.parent != nil {
			key = im.catKey[*c.parent]
		}
		if key == "" {
			key = "daily"
		}
		im.catKey[c.id] = key
		if restricted[c.id] {
			im.catRank[c.id] = 255
		}
		for _, s := range []string{c.slug, fmt.Sprint(c.id)} {
			if s == "" {
				continue
			}
			if _, err := im.tx.Exec(ctx, `INSERT INTO legacy_category_map (slug, key) VALUES ($1,$2) ON CONFLICT (slug) DO UPDATE SET key=EXCLUDED.key`, s, key); err != nil {
				return err
			}
		}
		log.Printf("  category %d %s (%s) → %s%s", c.id, c.name, c.slug, key, map[bool]string{true: " [private]"}[restricted[c.id]])
	}
	return nil
}

var reLegacyAlgo = regexp.MustCompile(`^\$pbkdf2-sha256\$i=(\d+),l=32\$$`)

func (im *importer) importMembers(ctx context.Context) error {
	rows, err := im.src.Query(ctx, `SELECT u.id, u.username, u.created_at, u.last_seen_at, u.admin, u.moderator, u.trust_level,
			GREATEST(u.silenced_till, u.suspended_till), e.email, p.password_hash, p.password_salt, p.password_algorithm, pr.bio_raw
		FROM users u
		LEFT JOIN user_emails e ON e.user_id=u.id AND e."primary"
		LEFT JOIN user_passwords p ON p.user_id=u.id
		LEFT JOIN user_profiles pr ON pr.user_id=u.id
		WHERE u.id > 0 ORDER BY u.id`)
	if err != nil {
		return err
	}
	defer rows.Close()
	type mrow struct {
		id                     int64
		name                   string
		created                time.Time
		seen                   *time.Time
		admin, mod             bool
		trust                  int
		until                  *time.Time
		email, hash, salt, alg *string
		bio                    *string
	}
	var list []mrow
	for rows.Next() {
		var m mrow
		if err := rows.Scan(&m.id, &m.name, &m.created, &m.seen, &m.admin, &m.mod, &m.trust, &m.until, &m.email, &m.hash, &m.salt, &m.alg, &m.bio); err != nil {
			return err
		}
		list = append(list, m)
	}
	rows.Close()
	withPw := 0
	for _, m := range list {
		pw := "!" // no password: e-mail code login only
		if m.hash != nil && m.salt != nil && m.alg != nil {
			if sub := reLegacyAlgo.FindStringSubmatch(*m.alg); sub != nil {
				pw = "dpbkdf2$" + sub[1] + "$" + *m.salt + "$" + *m.hash
				withPw++
			}
		}
		coin := 0
		if m.trust >= 0 && m.trust < len(coinByTrust) {
			coin = coinByTrust[m.trust]
		}
		if m.admin && coin < 2500 {
			coin = 2500
		}
		var until any
		if m.until != nil && m.until.After(time.Now()) {
			until = *m.until
		}
		var bio any
		if m.bio != nil && strings.TrimSpace(*m.bio) != "" {
			bio = truncRunes(strings.TrimSpace(*m.bio), 300)
		}
		var email any
		if m.email != nil && *m.email != "" {
			email = strings.ToLower(*m.email)
		}
		if _, err := im.tx.Exec(ctx, `INSERT INTO members (id, name, email, password_hash, coin, bio, is_admin, suspended_until, created_at, last_active_at)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)`, m.id, m.name, email, pw, coin, bio, m.admin, until, m.created, m.seen); err != nil {
			return fmt.Errorf("member %d %s: %w", m.id, m.name, err)
		}
		if coin > 0 { // the starting balance gets a ledger line, or /credit is empty
			reason := fmt.Sprintf("旧站迁移初始鸡腿（信任等级 TL%d）", m.trust)
			if m.admin {
				reason = "旧站迁移初始鸡腿（管理员）"
			}
			if _, err := im.tx.Exec(ctx, `INSERT INTO coin_logs (member_id, diff, balance, reason, created_at) VALUES ($1,$2,$2,$3,$4)`,
				m.id, coin, reason, m.created); err != nil {
				return fmt.Errorf("coin log %d: %w", m.id, err)
			}
		}
		im.members[m.id] = true
		if m.admin {
			if im.adminID == 0 {
				im.adminID = m.id
			}
			role := 2
			if m.id == im.adminID {
				role = 1 // 站长
			}
			im.tx.Exec(ctx, `INSERT INTO member_roles (member_id, role_id) VALUES ($1,$2) ON CONFLICT DO NOTHING`, m.id, role)
		} else if m.mod {
			im.tx.Exec(ctx, `INSERT INTO member_roles (member_id, role_id) VALUES ($1,2) ON CONFLICT DO NOTHING`, m.id)
		}
	}
	if im.adminID == 0 {
		return fmt.Errorf("no admin user in the source database")
	}
	log.Printf("  %d members, %d with a password, admin #%d", len(list), withPw, im.adminID)
	return nil
}

// author maps Discourse system users (id <= 0) and unknown users to the admin.
func (im *importer) author(id int64) int64 {
	if id > 0 && im.members[id] {
		return id
	}
	return im.adminID
}

func (im *importer) avatars(ctx context.Context) error {
	if *uploadsDir == "" {
		log.Print("  -uploads not given, skipping avatars")
		return nil
	}
	rows, err := im.src.Query(ctx, `SELECT id, uploaded_avatar_id FROM users WHERE id > 0 AND uploaded_avatar_id IS NOT NULL`)
	if err != nil {
		return err
	}
	type av struct{ uid, upload int64 }
	var list []av
	for rows.Next() {
		var a av
		rows.Scan(&a.uid, &a.upload)
		list = append(list, a)
	}
	rows.Close()
	ok, failed := 0, 0
	for _, a := range list {
		url := im.uploadURL[a.upload]
		if url == "" || !strings.HasPrefix(url, "/uploads/") {
			failed++
			continue
		}
		data, err := os.ReadFile(filepath.Join(*uploadsDir, filepath.FromSlash(strings.TrimPrefix(url, "/uploads/"))))
		if err != nil {
			failed++
			continue
		}
		pngData, err := avatarPNG(data)
		if err != nil {
			failed++
			continue
		}
		if _, err := im.tx.Exec(ctx, `INSERT INTO avatars (member_id, data) VALUES ($1,$2) ON CONFLICT (member_id) DO UPDATE SET data=EXCLUDED.data`, a.uid, pngData); err != nil {
			return err
		}
		ok++
	}
	log.Printf("  %d avatars imported, %d skipped (missing or unsupported format)", ok, failed)
	return nil
}

// avatarPNG center-crops to a square and scales down to at most 200 px.
func avatarPNG(data []byte) ([]byte, error) {
	src, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	b := src.Bounds()
	side := b.Dx()
	if b.Dy() < side {
		side = b.Dy()
	}
	x0, y0 := b.Min.X+(b.Dx()-side)/2, b.Min.Y+(b.Dy()-side)/2
	size := side
	if size > 200 {
		size = 200
	}
	dst := image.NewRGBA(image.Rect(0, 0, size, size))
	scale := float64(side) / float64(size)
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			// box filter over the source pixels covered by this target pixel
			sx0, sy0 := int(float64(x)*scale), int(float64(y)*scale)
			sx1, sy1 := int(float64(x+1)*scale), int(float64(y+1)*scale)
			if sx1 <= sx0 {
				sx1 = sx0 + 1
			}
			if sy1 <= sy0 {
				sy1 = sy0 + 1
			}
			var r, g, bl, al, n uint64
			for yy := sy0; yy < sy1; yy++ {
				for xx := sx0; xx < sx1; xx++ {
					cr, cg, cb, ca := src.At(x0+xx, y0+yy).RGBA()
					r, g, bl, al, n = r+uint64(cr), g+uint64(cg), bl+uint64(cb), al+uint64(ca), n+1
				}
			}
			i := dst.PixOffset(x, y)
			dst.Pix[i], dst.Pix[i+1], dst.Pix[i+2], dst.Pix[i+3] = uint8(r/n>>8), uint8(g/n>>8), uint8(bl/n>>8), uint8(al/n>>8)
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, dst); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

type dpost struct {
	id, userID, lastEditor int64
	number, version        int
	raw                    string
	created, updated       time.Time
	hidden                 bool
}

func (im *importer) topics(ctx context.Context) error {
	rows, err := im.src.Query(ctx, `SELECT id, title, category_id, COALESCE(user_id, -1), created_at, bumped_at, updated_at, views,
			pinned_globally, closed OR archived, deleted_at IS NOT NULL, visible
		FROM topics WHERE archetype='regular' ORDER BY id`)
	if err != nil {
		return err
	}
	type topic struct {
		id, user                      int64
		cat                           *int64
		title                         string
		created, bumped, updated      time.Time
		views                         int64
		pinned, locked, deleted, visi bool
	}
	var topics []topic
	for rows.Next() {
		var t topic
		if err := rows.Scan(&t.id, &t.title, &t.cat, &t.user, &t.created, &t.bumped, &t.updated, &t.views, &t.pinned, &t.locked, &t.deleted, &t.visi); err != nil {
			return err
		}
		topics = append(topics, t)
	}
	rows.Close()

	postsByTopic := map[int64][]dpost{}
	rows, err = im.src.Query(ctx, `SELECT p.id, p.topic_id, COALESCE(p.user_id, -1), COALESCE(p.last_editor_id, p.user_id, -1), p.post_number, p.version, p.raw, p.created_at, p.updated_at, p.hidden
		FROM posts p JOIN topics t ON t.id=p.topic_id
		WHERE t.archetype='regular' AND p.post_type=1 AND (p.deleted_at IS NULL OR p.post_number=1)
		ORDER BY p.topic_id, p.post_number`)
	if err != nil {
		return err
	}
	for rows.Next() {
		var p dpost
		var tid int64
		if err := rows.Scan(&p.id, &tid, &p.userID, &p.lastEditor, &p.number, &p.version, &p.raw, &p.created, &p.updated, &p.hidden); err != nil {
			return err
		}
		postsByTopic[tid] = append(postsByTopic[tid], p)
	}
	rows.Close()

	nTopics, nComments := 0, 0
	for _, t := range topics {
		ps := postsByTopic[t.id]
		if len(ps) == 0 || ps[0].number != 1 {
			log.Printf("  skip topic %d %q: no first post", t.id, t.title)
			continue
		}
		cat, rank := "daily", 0
		if t.cat != nil {
			if k := im.catKey[*t.cat]; k != "" {
				cat = k
			}
			rank = im.catRank[*t.cat]
		}
		if !t.visi {
			rank = 255
		}
		last := ps[len(ps)-1]
		title := replaceEmoji(strings.TrimSpace(t.title))
		if _, err := im.tx.Exec(ctx, `INSERT INTO posts (id, member_id, category, title, rank, views, comment_count, next_floor, last_comment_at,
				last_commenter_id, last_floor, pinned, locked, deleted, created_at, updated_at)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$7,$8,$9,$10,$11,$12,$13,$14,$15)`,
			t.id, im.author(t.user), cat, truncRunes(title, 100), rank, t.views, len(ps), last.created,
			im.author(last.userID), len(ps)-1, t.pinned, t.locked, t.deleted, t.created, t.updated); err != nil {
			return fmt.Errorf("topic %d: %w", t.id, err)
		}
		im.topicPost[t.id] = t.id
		for floor, p := range ps {
			mdText := im.convert(p.raw)
			if mdText == "" {
				mdText = "（空）"
			}
			var editedAt, editedBy any
			if p.version > 1 {
				editedAt, editedBy = p.updated, im.author(p.lastEditor)
			}
			var cid int64
			if err := im.tx.QueryRow(ctx, `INSERT INTO comments (post_id, member_id, floor, markdown, html, created_at, edited_at, edited_by, hidden)
				VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9) RETURNING id`,
				t.id, im.author(p.userID), floor, mdText, im.render(mdText), p.created, editedAt, editedBy, p.hidden).Scan(&cid); err != nil {
				return fmt.Errorf("topic %d post %d: %w", t.id, p.number, err)
			}
			im.postFloor[p.id] = cid
			if _, err := im.tx.Exec(ctx, `INSERT INTO legacy_post_map (topic_id, post_number, floor) VALUES ($1,$2,$3)`, t.id, p.number, floor); err != nil {
				return err
			}
			nComments++
		}
		nTopics++
	}
	log.Printf("  %d topics, %d posts (floor 0 included)", nTopics, nComments)
	return nil
}

func (im *importer) likes(ctx context.Context) error {
	rows, err := im.src.Query(ctx, `SELECT post_id, COALESCE(user_id, -1), created_at FROM post_actions WHERE post_action_type_id=2 AND deleted_at IS NULL`)
	if err != nil {
		return err
	}
	type like struct {
		post, user int64
		at         time.Time
	}
	var list []like
	for rows.Next() {
		var l like
		rows.Scan(&l.post, &l.user, &l.at)
		list = append(list, l)
	}
	rows.Close()
	n := 0
	for _, l := range list {
		cid, ok := im.postFloor[l.post]
		if !ok || !im.members[l.user] {
			continue
		}
		tag, err := im.tx.Exec(ctx, `INSERT INTO comment_reactions (comment_id, member_id, kind, created_at) VALUES ($1,$2,'upvote',$3) ON CONFLICT DO NOTHING`, cid, l.user, l.at)
		if err != nil {
			return err
		}
		n += int(tag.RowsAffected())
	}
	_, err = im.tx.Exec(ctx, `UPDATE comments c SET upvote_count=x.n FROM (SELECT comment_id, count(*) n FROM comment_reactions WHERE kind='upvote' GROUP BY 1) x WHERE x.comment_id=c.id`)
	log.Printf("  %d upvotes", n)
	return err
}

func (im *importer) bookmarks(ctx context.Context) error {
	rows, err := im.src.Query(ctx, `SELECT b.user_id, CASE WHEN b.bookmarkable_type='Topic' THEN b.bookmarkable_id ELSE p.topic_id END, b.created_at
		FROM bookmarks b LEFT JOIN posts p ON b.bookmarkable_type='Post' AND p.id=b.bookmarkable_id
		WHERE b.bookmarkable_type IN ('Topic','Post')`)
	if err != nil {
		return err
	}
	type bm struct {
		user  int64
		topic *int64
		at    time.Time
	}
	var list []bm
	for rows.Next() {
		var b bm
		rows.Scan(&b.user, &b.topic, &b.at)
		list = append(list, b)
	}
	rows.Close()
	n := 0
	for _, b := range list {
		if b.topic == nil || !im.members[b.user] {
			continue
		}
		if _, ok := im.topicPost[*b.topic]; !ok {
			continue
		}
		tag, err := im.tx.Exec(ctx, `INSERT INTO collections (member_id, post_id, created_at) VALUES ($1,$2,$3) ON CONFLICT DO NOTHING`, b.user, *b.topic, b.at)
		if err != nil {
			return err
		}
		n += int(tag.RowsAffected())
	}
	log.Printf("  %d collections", n)
	return nil
}

// Two-person private messages (system messages and group messages are skipped).
func (im *importer) messages(ctx context.Context) error {
	rows, err := im.src.Query(ctx, `SELECT t.id, array_agg(a.user_id ORDER BY a.user_id)
		FROM topics t JOIN topic_allowed_users a ON a.topic_id=t.id
		WHERE t.archetype='private_message' AND t.deleted_at IS NULL
		GROUP BY t.id HAVING count(*)=2 AND min(a.user_id) > 0`)
	if err != nil {
		return err
	}
	pairs := map[int64][2]int64{}
	for rows.Next() {
		var id int64
		var users []int64
		rows.Scan(&id, &users)
		if len(users) == 2 && im.members[users[0]] && im.members[users[1]] {
			pairs[id] = [2]int64{users[0], users[1]}
		}
	}
	rows.Close()
	rows, err = im.src.Query(ctx, `SELECT topic_id, COALESCE(user_id, -1), raw, created_at FROM posts
		WHERE post_type=1 AND deleted_at IS NULL AND topic_id = ANY($1) ORDER BY created_at, id`, keys(pairs))
	if err != nil {
		return err
	}
	type msg struct {
		topic, user int64
		raw         string
		at          time.Time
	}
	var list []msg
	for rows.Next() {
		var m msg
		rows.Scan(&m.topic, &m.user, &m.raw, &m.at)
		list = append(list, m)
	}
	rows.Close()
	n := 0
	for _, m := range list {
		p := pairs[m.topic]
		to := p[0]
		if to == m.user {
			to = p[1]
		}
		if to == m.user || !im.members[m.user] {
			continue
		}
		body := im.convert(m.raw)
		if body == "" {
			continue
		}
		if _, err := im.tx.Exec(ctx, `INSERT INTO messages (sender_id, receiver_id, content, is_markdown, viewed, created_at) VALUES ($1,$2,$3,true,true,$4)`,
			m.user, to, body, m.at); err != nil {
			return err
		}
		n++
	}
	log.Printf("  %d messages in %d conversations", n, len(pairs))
	return nil
}

func keys(m map[int64][2]int64) []int64 {
	out := make([]int64, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}

func (im *importer) counters(ctx context.Context) error {
	for _, q := range []string{
		`UPDATE posts p SET collection_count=(SELECT count(*) FROM collections c WHERE c.post_id=p.id)`,
		`UPDATE members m SET
			n_post=(SELECT count(*) FROM posts p WHERE p.member_id=m.id AND NOT p.deleted),
			n_comment=(SELECT count(*) FROM comments c WHERE c.member_id=m.id AND c.floor>0 AND NOT c.deleted),
			n_collection=(SELECT count(*) FROM collections c WHERE c.member_id=m.id),
			n_follows=(SELECT count(*) FROM follows f WHERE f.follower_id=m.id),
			n_fans=(SELECT count(*) FROM follows f WHERE f.followee_id=m.id)`,
		`SELECT setval('members_id_seq', GREATEST((SELECT max(id) FROM members), 1))`,
		`SELECT setval('posts_id_seq', GREATEST((SELECT max(id) FROM posts), 1))`,
		`SELECT setval('comments_id_seq', GREATEST((SELECT max(id) FROM comments), 1))`,
		`SELECT setval('messages_id_seq', GREATEST((SELECT max(id) FROM messages), 1))`,
	} {
		if _, err := im.tx.Exec(ctx, q); err != nil {
			return fmt.Errorf("%s: %w", q[:40], err)
		}
	}
	return nil
}

func truncRunes(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n])
}
