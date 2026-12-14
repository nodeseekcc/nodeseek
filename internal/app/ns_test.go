package app

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/redis/go-redis/v9"
	"nodeseek/internal/config"
	"nodeseek/internal/db"
	"nodeseek/internal/markdown"
	"nodeseek/web"
)

type nsRoundTrip func(*http.Request) (*http.Response, error)

func (f nsRoundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func nsResponse(s string) *http.Response {
	return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(s))}
}

type nsDial func(context.Context, string, string) (net.Conn, error)

func (d nsDial) DialContext(ctx context.Context, n, a string) (net.Conn, error) { return d(ctx, n, a) }

func TestWarpNoFallback(t *testing.T) {
	for _, invalid := range []string{"http://proxy:1080", "socks5h://proxy", "not a URL"} {
		if _, err := newWarp(invalid); err == nil {
			t.Fatalf("accepted %s", invalid)
		}
	}
	w, err := newWarp("")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.dial(t.Context(), "tcp", "127.0.0.1:80"); err == nil || !strings.Contains(err.Error(), "blocked") {
		t.Fatal(err)
	}
	w, err = newWarp("socks5h://127.0.0.1:40000")
	if err != nil {
		t.Fatal(err)
	}
	called := 0
	w.socks = nsDial(func(_ context.Context, network, addr string) (net.Conn, error) {
		if network != "tcp" || addr != "www.nodeseek.com:443" {
			t.Errorf("unexpected destination %s %s", network, addr)
		}
		called++
		return nil, errors.New("proxy lost")
	})
	for _, s := range []string{"warp=off", "xwarp=on", "warp=on", "warp=plus"} {
		w.probe.Transport = nsRoundTrip(func(req *http.Request) (*http.Response, error) {
			if req.URL.String() != "https://www.cloudflare.com/cdn-cgi/trace" {
				t.Fatal(req.URL)
			}
			return nsResponse(s + "\n"), nil
		})
		called = 0
		_, err := w.dial(t.Context(), "tcp", "www.nodeseek.com:443")
		if err == nil || (called == 1) != (s == "warp=on" || s == "warp=plus") {
			t.Fatalf("%s: %d, %v", s, called, err)
		}
	}
}

func nsFixture(jsonText string) string {
	return `<script type="application/json" id="temp-script">` + base64.StdEncoding.EncodeToString([]byte(jsonText)) + `</script>`
}
func TestNSParse(t *testing.T) {
	if _, err := parseNSList([]byte(`<a href="/post-7-1">unrelated</a>`)); err == nil {
		t.Fatal("accepted unrelated link")
	}
	for _, bad := range []string{"challenge", nsFixture(`{"postData":{"postId":9,"postPage":1,"postPageCount":2,"rank":1}}`), nsFixture(`{"postData":{"postId":7,"postPage":1,"postPageCount":2}}`)} {
		if _, err := parseNSThread([]byte(bad), 9, 1); err == nil {
			t.Fatal("accepted wrong post")
		}
	}
}

// Run with a disposable Postgres database and Redis instance. No public
// network is involved, even in the claim or sign-in paths.
func TestNodeSeekIntegration(t *testing.T) {
	dsn, addr := os.Getenv("NS_TEST_DATABASE_URL"), os.Getenv("NS_TEST_REDIS")
	if dsn == "" || addr == "" {
		t.Skip("set NS_TEST_DATABASE_URL and NS_TEST_REDIS")
	}
	ctx := t.Context()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	admin, err := pgx.Connect(ctx, dsn)
	must(err)
	defer admin.Close(ctx)
	// pg_trgm is database-wide, but its operator class belongs to the
	// disposable schema. Serialize suites sharing a Postgres instance.
	_, err = admin.Exec(ctx, "SELECT pg_advisory_lock(87342004)")
	must(err)
	schema := "ns_test_" + randHex(8)
	_, err = admin.Exec(ctx, "CREATE SCHEMA "+schema)
	must(err)
	defer admin.Exec(ctx, "DROP SCHEMA "+schema+" CASCADE")
	// Pool connections inherit this schema through the DSN.
	sep := "?"
	if strings.Contains(dsn, "?") {
		sep = "&"
	}
	pool, err := db.Open(ctx, dsn+sep+"search_path="+schema+",public")
	must(err)
	defer pool.Close()
	rdb := redis.NewClient(&redis.Options{Addr: addr})
	defer rdb.Close()
	defer rdb.Del(ctx, "rl:ns-claim:192.0.2.1", "rl:signin:192.0.2.1")
	must(rdb.Ping(ctx).Err())
	md, err := markdown.New(nil, 1)
	must(err)
	a, err := New(&config.Config{SiteURL: "https://new.example", SiteHost: "new.example", SessionTTL: time.Hour}, pool, rdb, md, web.Templates())
	must(err)
	h := a.Handler()
	// Imports before the first registration must not consume the owner slot.
	must(a.withTx(ctx, func(tx pgx.Tx) error {
		_, err := nsMember(ctx, tx, 30, "early")
		return err
	}))
	must(rdb.Set(ctx, "ecode:register:owner@example.test", "123456", time.Minute).Err())
	reg := httptest.NewRequest("POST", "/api/account/register", strings.NewReader(`{"username":"ALICE","email":"owner@example.test","password":"owner-test","captcha":"123456"}`))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, reg)
	if len(rec.Result().Cookies()) == 0 {
		t.Fatal(rec.Body.String())
	}
	var existing int64
	must(pool.QueryRow(ctx, `SELECT id FROM members WHERE name='ALICE' AND is_admin AND ns_uid IS NULL`).Scan(&existing))
	const first = `{"commentId":80,"floorIndex":0,"poster":{"uid":31,"name":"Alice"},"markdown":"**正文**","time":{"createdDate":"2026-01-01T01:00:00Z"}}`
	const reply = `{"commentId":81,"floorIndex":1,"poster":{"uid":32,"name":"小明"},"markdown":"test","time":{"createdDate":"2026-01-02T01:00:00Z"}}`
	const more = `{"commentId":91,"floorIndex":11,"poster":{"uid":31,"name":"Alice"},"markdown":"another","time":{"createdDate":"2026-01-03T01:00:00Z"}}`
	readme := ""
	activity := 11
	profileID := 31
	a.ns.Transport = nsRoundTrip(func(r *http.Request) (*http.Response, error) {
		if r.URL.Scheme != "https" || r.URL.Host != "www.nodeseek.com" || r.Header.Get("Cookie") != "" {
			t.Fatal("unexpected request")
		}
		switch uri := r.URL.RequestURI(); uri {
		case "/?sortBy=postTime", "/?sortBy=replyTime":
			return nsResponse(fmt.Sprintf(`<li class="post-list-item"><a href="/post-8-1">主题</a><a class="info-last-comment-time" href="/post-8-2#%d"></a></li>`, activity)), nil
		case "/post-8-1":
			return nsResponse(nsFixture(`{"postData":{"postId":8,"title":"主题","category":"tech","postPage":1,"postPageCount":2,"comments":[` + first + "," + reply + "," + reply + `]}}`)), nil
		case "/post-8-2":
			comments := reply + "," + more
			if activity == 12 {
				comments += "," + strings.ReplaceAll(strings.ReplaceAll(more, "91", "92"), "11", "12")
			}
			return nsResponse(nsFixture(`{"postData":{"postId":8,"postPage":2,"postPageCount":2,"comments":[` + comments + `]}}`)), nil
		case "/api/account/getInfo/31?readme=1":
			return nsResponse(fmt.Sprintf(`{"success":true,"detail":{"member_id":%d,"readme":%q}}`, profileID, readme)), nil
		default:
			t.Fatalf("unexpected URL %s", uri)
		}
		return nil, errors.New("bad path")
	})
	must(a.nsCycle(ctx, 0))
	must(a.nsCycle(ctx, 0))
	var uid int64
	var hash string
	must(pool.QueryRow(ctx, `SELECT id,password_hash FROM members WHERE ns_uid=31 AND name='Alice_ns' AND n_post=1 AND n_comment=1 AND NOT is_admin`).Scan(&uid, &hash))
	if uid == existing || checkPassword(hash, "!nodeseek") {
		t.Fatal("unclaimed user can sign in")
	}
	var count int
	must(pool.QueryRow(ctx, `SELECT count(*) FROM members WHERE ns_uid=32 AND name='小明' AND n_comment=1`).Scan(&count))
	if count != 1 {
		t.Fatal("reply owner")
	}
	request := func(method, path, body string, cookie *http.Cookie) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("X-NS-Claim", "1")
		if cookie != nil {
			req.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != 200 {
			t.Fatalf("%s: %d %s", path, w.Code, w.Body.String())
		}
		return w
	}
	// A round trip through the actual server templates catches discrepancies
	// between the JSON fixtures, HTML attributes and the Vue data contract.
	list, err := parseNSList(request("GET", "/?sortBy=postTime", "", nil).Body.Bytes())
	must(err)
	if len(list) != 1 {
		t.Fatalf("unexpected list: %v", list)
	}
	post := request("GET", "/post-"+itoa(list[0].id)+"-1", "", nil)
	if !strings.Contains(post.Body.String(), "https://www.nodeseek.com/post-8-1") {
		t.Fatal("missing source link")
	}
	roundTrip, err := parseNSThread(post.Body.Bytes(), list[0].id, 1)
	must(err)
	if len(roundTrip.Comments) != 3 || roundTrip.Comments[0].Markdown != "**正文**" || roundTrip.Comments[0].Poster.UID != uid {
		t.Fatal("unexpected post data")
	}
	profile := "/space/" + itoa(uid)
	if !strings.Contains(request("GET", profile, "", nil).Body.String(), "认领账户") || strings.Contains(request("GET", "/space/"+itoa(existing), "", nil).Body.String(), "认领账户") {
		t.Fatal("wrong claim UI")
	}
	defer rdb.Del(ctx, "rl:ns-target:"+itoa(uid))
	api := "/api/account/nodeseek/" + itoa(uid) + "/"
	start := request("POST", api+"prepare", "{}", nil)
	var data struct{ Link string }
	must(json.Unmarshal(start.Body.Bytes(), &data))
	if !strings.HasPrefix(data.Link, "https://new.example/#ns-claim=") {
		t.Fatal(start.Body.String())
	}
	cookie := start.Result().Cookies()[0]
	claim := func(c *http.Cookie, want bool) {
		t.Helper()
		w := request("POST", api+"claim", `{"password":"safe-test"}`, c)
		var result struct{ Success bool }
		must(json.Unmarshal(w.Body.Bytes(), &result))
		if result.Success != want {
			t.Fatal(w.Body.String())
		}
		if want && len(w.Result().Cookies()) == 0 {
			t.Fatal("no login session")
		}
	}
	readme = "https://new.example/"
	claim(cookie, false)
	readme = data.Link + "-fake"
	claim(cookie, false)
	readme = "about me\n" + data.Link + "\n"
	claim(nil, false)
	profileID = 32
	claim(cookie, false)
	profileID = 31
	claim(cookie, true)
	claim(cookie, false)
	if strings.Contains(request("GET", profile, "", nil).Body.String(), "认领账户") {
		t.Fatal("still claimable")
	}
	login := request("POST", "/api/account/signIn", `{"username":"Alice_ns","password":"safe-test"}`, nil)
	if len(login.Result().Cookies()) == 0 {
		t.Fatal(login.Body.String())
	}
	activity = 12
	must(a.nsCycle(ctx, 0))
	must(pool.QueryRow(ctx, `SELECT count(*) FROM posts p JOIN comments c ON c.post_id=p.id
 WHERE p.ns_post_id=8 AND p.next_floor=4 AND p.comment_count=4 AND p.last_floor=3 AND c.member_id=$1`, uid).Scan(&count))
	if count != 3 {
		t.Fatal("duplicate or misattributed comments", count)
	}
	// An intervening local reply occupies the next floor. A subsequent
	// import must append without overwriting it or bumping the thread back.
	_, err = pool.Exec(ctx, `INSERT INTO comments(post_id,member_id,floor,markdown,html)
		SELECT id,$1,next_floor,'local','local' FROM posts WHERE ns_post_id=8`, existing)
	must(err)
	_, err = pool.Exec(ctx, `UPDATE posts SET next_floor=5,last_floor=4,comment_count=5,
		last_comment_at='2030-01-01T00:00:00Z',last_commenter_id=$1 WHERE ns_post_id=8`, existing)
	must(err)
	page, err := parseNSThread([]byte(nsFixture(`{"postData":{"postId":8,"postPage":2,"postPageCount":2,"comments":[`+strings.Replace(more, "91", "93", 1)+`]}}`)), 8, 2)
	must(err)
	must(a.storeNSThread(ctx, page))
	must(a.storeNSThread(ctx, page))
	must(pool.QueryRow(ctx, `SELECT count(*) FROM posts p JOIN comments c ON c.post_id=p.id
		WHERE p.ns_post_id=8 AND p.next_floor=6 AND p.comment_count=6 AND p.last_commenter_id=$1
		AND c.floor=5 AND c.ns_comment_id=93`, existing).Scan(&count))
	if count != 1 {
		t.Fatal("local reply collision")
	}
	defer rdb.Del(ctx, "ns:feed:cached")
	a.ns.Transport = nsRoundTrip(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host == "rss.nodeseek.com" {
			return nsResponse(`<rss><channel><ttl>60</ttl>
			<item><guid isPermaLink="false">99</guid><link>https://www.nodeseek.com/post-99-1</link></item>
			<item><guid>100</guid><link>https://example.invalid/post-100-1</link></item>
			</channel></rss>`), nil
		}
		resp := nsResponse("challenge")
		resp.StatusCode = 403
		return resp, nil
	})
	if !errors.Is(a.nsCycle(ctx, 0), nsHTTPError(403)) {
		t.Fatal("expected upstream refusal")
	}
	must(pool.QueryRow(ctx, `SELECT count(*) FROM ns_queue WHERE activity='rss' AND remote_id=99`).Scan(&count))
	if count != 1 {
		t.Fatal("RSS fallback lost public topic")
	}
	must(pool.QueryRow(ctx, `SELECT count(*) FROM posts WHERE ns_post_id>=99`).Scan(&count))
	if count != 0 {
		t.Fatal("published without stable author ID")
	}
}
