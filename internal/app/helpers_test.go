package app

import (
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestLevelFromCoin(t *testing.T) {
	cases := map[int]int{-5: 0, 0: 0, 95: 0, 100: 1, 399: 1, 400: 2, 470: 2, 1071: 3, 2500: 5, 3600: 6, 18260: 6}
	for coin, want := range cases {
		if got := levelFromCoin(coin); got != want {
			t.Errorf("levelFromCoin(%d)=%d want %d", coin, got, want)
		}
	}
}

func TestPageOfFloor(t *testing.T) {
	cases := map[int]int{0: 1, 1: 1, 10: 1, 11: 2, 831: 84, 598: 60}
	for f, want := range cases {
		if got := pageOfFloor(f); got != want {
			t.Errorf("pageOfFloor(%d)=%d want %d", f, got, want)
		}
	}
}

func TestDayID(t *testing.T) {
	// observed on the original site: 2026-12-13 (CST) is day 1528
	if got := dayID(time.Date(2026, 12, 13, 0, 30, 0, 0, cst)); got != 1528 {
		t.Fatalf("dayID=%d want 1528", got)
	}
	if got := dayID(time.Date(2026, 12, 12, 16, 10, 0, 0, time.UTC)); got != 1528 {
		t.Fatalf("dayID(UTC 16:10 previous day)=%d want 1528", got)
	}
}

func TestRelTime(t *testing.T) {
	now := time.Now()
	cases := []struct {
		d    time.Duration
		want string
	}{{2 * time.Second, "2s ago"}, {41 * time.Minute, "41min ago"}, {9*time.Hour + 39*time.Minute, "9h 39min ago"}, {144 * 24 * time.Hour, "144days ago"}}
	for _, c := range cases {
		if got := relTime(now.Add(-c.d)); got != c.want {
			t.Errorf("relTime(-%v)=%q want %q", c.d, got, c.want)
		}
	}
}

func TestBuildPager(t *testing.T) {
	url := func(n int) string { return "/page-" + itoa(n) }
	p := buildPager("pager-top", 1, 100, false, url)
	if p.Prev != "" || p.Next != "/page-2" || p.First != nil || p.Last == nil || p.Last.N != 100 || len(p.Pages) != 5 || !p.Pages[0].Cur {
		t.Fatalf("page 1: %+v", p)
	}
	p = buildPager("pager-top", 2, 100, false, url)
	if p.Pages[0].N != 1 || p.First != nil || !p.Pages[1].Cur {
		t.Fatalf("page 2: %+v", p)
	}
	p = buildPager("pager-top", 50, 100, true, url)
	if len(p.Pages) != 3 || p.Pages[0].N != 49 || p.First == nil {
		t.Fatalf("mobile page 50: %+v", p)
	}
	p = buildPager("x", 1, 1, false, url)
	if len(p.Pages) != 1 || p.Next != "" {
		t.Fatalf("single page: %+v", p)
	}
}

func TestExtractMentions(t *testing.T) {
	html := `<p><a href="/member?t=%E5%B0%8F%E5%8F%B7">@小号</a> <a href="/member?t=bob">@bob</a> <a href="/member?t=BOB">@BOB</a></p>`
	got := extractMentions(html)
	if strings.Join(got, ",") != "小号,bob" {
		t.Fatalf("mentions=%v", got)
	}
}

func TestPlainText(t *testing.T) {
	if got := plainText("<p>网站由 <a href=\"x\">@a</a> 完整开发</p>\n<p>a &amp; b</p>"); got != "网站由@a完整开发a&b" {
		t.Fatalf("plainText=%q", got)
	}
}

func TestFlexInt(t *testing.T) {
	var v struct {
		A, B, C, D flexInt
	}
	if err := decodeJSONString(`{"A":9,"B":"5","C":null,"D":"x"}`, &v); err != nil {
		t.Fatal(err)
	}
	if !v.A.Valid || v.A.V != 9 || !v.B.Valid || v.B.V != 5 || v.C.Valid || v.D.Valid {
		t.Fatalf("%+v", v)
	}
}

func TestTemplatesParse(t *testing.T) {
	tpl, err := loadTemplates(osDirFS("../../web/templates"))
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"notice", "list", "post", "space", "new_discussion", "signIn", "emailSignIn", "register",
		"notification", "setting", "board", "progress", "credit", "stardust-list", "stardust-payment", "fans", "invite",
		"ruling", "lucky", "friends", "providers", "findUser", "jump"} {
		if tpl[name] == nil {
			t.Errorf("missing template %s", name)
		}
	}
}

func TestJumpHelpers(t *testing.T) {
	for host, want := range map[string]string{"www.github.com": "github.com", "a.b.t.me": "t.me", "localhost": "localhost", "GitHub.COM.": "github.com"} {
		if got := registrable(host); got != want {
			t.Errorf("registrable(%q)=%q want %q", host, got, want)
		}
	}
	u, _ := url.Parse("https://www.dmit.io/cart?aff=123&pid=9")
	stripAffiliate(u)
	if u.String() != "https://www.dmit.io/cart?pid=9" {
		t.Errorf("stripAffiliate: %s", u)
	}
}
