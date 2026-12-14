package markdown

import (
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

var update = flag.Bool("update", false, "rewrite the html of testdata/golden.json")

// stickerFixture creates a sticker directory with the files the tests use.
func stickerFixture(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	for _, f := range []string{
		"ac/01.png", "ac/02.png", "xhj/001.png", "xhj/020.gif", "yct/003.gif",
		"emoji/05.webm", "emoji/05.mov", "app/vote.png",
	} {
		p := filepath.Join(dir, f)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func newRenderer(t *testing.T, hosts []string, size int) *Renderer {
	t.Helper()
	r, err := New(hosts, size, WithStickerDir(stickerFixture(t)))
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestGolden(t *testing.T) {
	r := newRenderer(t, []string{"localhost:8080"}, 2)
	b, err := os.ReadFile("testdata/golden.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		MD   string `json:"md"`
		HTML string `json:"html"`
	}
	if err := json.Unmarshal(b, &cases); err != nil {
		t.Fatal(err)
	}
	for i, c := range cases {
		got, err := r.Render(c.MD)
		if err != nil {
			t.Fatalf("case %d: %v", i, err)
		}
		if *update {
			cases[i].HTML = got
		} else if got != c.HTML {
			t.Errorf("case %d mismatch\n got: %q\nwant: %q", i, got, c.HTML)
		}
	}
	if *update {
		out, err := json.MarshalIndent(cases, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile("testdata/golden.json", append(out, '\n'), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	t.Logf("%d golden cases", len(cases))
}

func TestEdgeCases(t *testing.T) {
	r := newRenderer(t, nil, 1)
	tests := map[string]string{
		":xhj020:":                           `<p><img class="sticker" src="/static/image/sticker/xhj/020.gif" loading="lazy" alt="xhj020"></p>` + "\n",
		"@小号 hi":                             `<p><a href="/member?t=%E5%B0%8F%E5%8F%B7">@小号</a> hi</p>` + "\n",
		"[a](https://example.com/a?b=c&d=e)": `<p><a href="/jump?to=https%3A%2F%2Fexample.com%2Fa%3Fb%3Dc%26d%3De" target="_blank">a</a></p>` + "\n",
		"https://www.nodeseek.com/post-1-1":  `<p><a href="/post-1-1">https://www.nodeseek.com/post-1-1</a></p>` + "\n",
		"# t":                                "<h2>t</h2>\n",
		"nsapp://vote?id=12":                 `<p><a href="javascript://void(0)" data-href="nsapp://vote?id=12">nsapp://vote?id=12</a></p>` + "\n",
		":appvote: :br: :+1:":                `<p><img class="sticker" src="/static/image/sticker/app/vote.png" loading="lazy" alt="appvote"> <br/> 👍</p>` + "\n",
		"hi :) 好的:)":                         "<p>hi 😃 好的:)</p>\n",
		"1~2天，3~4天 ~~删~~":                    "<p>1~2天，3~4天 <s>删</s></p>\n",
		"###### h6":                          "<h6>h6</h6>\n",
		"x@bob （@bob） @alice@bob \\@carol":   `<p>x@bob （<a href="/member?t=bob">@bob</a>） <a href="/member?t=alice">@alice</a><a href="/member?t=bob">@bob</a> @carol</p>` + "\n",
		"见 example.com/a?b=1 。":              `<p>见 <a href="/jump?to=http%3A%2F%2Fexample.com%2Fa%3Fb%3D1" target="_blank">example.com/a?b=1</a> 。</p>` + "\n",
		"https://例子.com/路径":                  `<p><a href="/jump?to=https%3A%2F%2Fxn--fsqu00a.com%2F%25E8%25B7%25AF%25E5%25BE%2584" target="_blank">https://例子.com/路径</a></p>` + "\n",
		"(https://example.com/a).":           `<p>(<a href="/jump?to=https%3A%2F%2Fexample.com%2Fa" target="_blank">https://example.com/a</a>).</p>` + "\n",
		"<a@b.com> [m](mailto:a@b.com)":      `<p><a href="/jump?to=mailto%3Aa%40b.com" target="_blank">a@b.com</a> <a href="/jump?to=mailto%3Aa%40b.com" target="_blank">m</a></p>` + "\n",
		"[x](https://www.nodeseek.com:443/a?b#c) [y](/rel)": `<p><a href="/a?b#c">x</a> <a href="/rel">y</a></p>` + "\n",
		"[x](ftp://example.com)":                            "<p>[x](ftp://example.com)</p>\n",
		"::: details 标题\n内容\n:::":                           "<details><summary>标题</summary>\n<p>内容</p>\n</details>\n",
		":::: tabs\n::: tab-item A\nx\n:::\n::: tab-item B\ny\n:::\n::::": `<div class="nsk-magic-tabs"><div class="nsk-magic-tab-title">A</div>` + "\n" +
			`<div class="nsk-magic-tab-body"><p>x</p>` + "\n" + `</div><div class="nsk-magic-tab-title">B</div>` + "\n" +
			`<div class="nsk-magic-tab-body"><p>y</p>` + "\n" + `</div></div>` + "\n",
		"::: tabs\n::: tab-item A\nx\n:::\n:::": `<div class="nsk-magic-tabs"><div class="nsk-magic-tab-title">A</div>` + "\n" +
			`<div class="nsk-magic-tab-body"><p>x</p>` + "\n" + `</div></div>` + "\n<p>:::</p>\n",
		"> [!NOTE]\n> > nested":                             "<blockquote><p>[!NOTE]</p>\n<blockquote><p>nested</p>\n</blockquote></blockquote>",
		"![v](https://www.bilibili.com/video/BV1xx411c7mD)": `<p><iframe src="//player.bilibili.com/player.html?autoplay=0&high_quality=1&bvid=BV1xx411c7mD&page=1" scrolling="no" border="0" frameborder="no" framespacing="0" allowfullscreen="true"  style="width:100%" onload="resizeIframe(this)"> </iframe>` + "\n</p>\n",
		"```ansi\n\x1b[31mred\n```":                         `<pre><code class="language-ansi"><span data-ansicode="27"></span>[31mred` + "\n</code></pre>\n",
		"```nosuchlang\n<b>'\n```":                          "<pre><code class=\"language-nosuchlang\">&lt;b&gt;'\n</code></pre>\n",
	}
	for in, want := range tests {
		got, err := r.Render(in)
		if err != nil {
			t.Errorf("%q: %v", in, err)
			continue
		}
		if got != want {
			t.Errorf("%q\n got %q\nwant %q", in, got, want)
		}
	}
	for _, bad := range []string{"[x](https://)", "[x](https://a%20b)", "[x](http://example.com:99999/)", "<https://>"} {
		if _, err := r.Render(bad); err == nil || !strings.Contains(err.Error(), "Invalid URL") {
			t.Errorf("%q: expected Invalid URL error, got %v", bad, err)
		}
	}
	if got := r.MustRender("[x](https://)"); got != "<p>[x](https://)</p>\n" {
		t.Errorf("MustRender fallback: %q", got)
	}
	// collapsible alert with a custom (lower-cased, escaped) title
	got, err := r.Render("> [!TIP]+ My <Title>\n> body")
	if err != nil || !strings.HasPrefix(got, `<details class="markdown-alert markdown-alert-tip" dir="auto" open>`) ||
		!strings.Contains(got, "\n        my &lt;title&gt;\n        <svg class=\"alert-expand-icon\"") ||
		!strings.HasSuffix(got, "</summary><p>body</p>\n</details>") {
		t.Errorf("collapsible alert: %q %v", got, err)
	}
}

func TestStickerDir(t *testing.T) {
	r, err := New(nil, 0, WithStickerDir(filepath.Join(t.TempDir(), "missing")))
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := r.Render(":xhj020: :smile:"); got != "<p>:xhj020: 😄</p>\n" {
		t.Errorf("without stickers: %q", got)
	}
}

func TestHighlight(t *testing.T) {
	r := newRenderer(t, nil, 1)
	got, err := r.Render("```python\ndef f(x):\n    return 'a' # c\n```")
	want := `<pre><code class="language-python"><span class="hljs-keyword">def</span> <span class="hljs-title">f</span>(x):` + "\n" +
		`    <span class="hljs-keyword">return</span> <span class="hljs-string">&#x27;a&#x27;</span> <span class="hljs-comment"># c</span>` + "\n</code></pre>\n"
	if err != nil || got != want {
		t.Errorf("got  %q\nwant %q", got, want)
	}
}
