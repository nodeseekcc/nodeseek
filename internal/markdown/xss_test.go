package markdown

import (
	"strings"
	"testing"

	"golang.org/x/net/html"
)

var hostile = []string{
	"[x](javascript:alert(1))",
	"[x](JaVaScRiPt:alert(1))",
	"[x](  javascript:alert(1)  )",
	"[x](<javascript:alert(1)>)",
	"[x](&#106;avascript:alert(1))",
	"[x](javascript&#58;alert(1))",
	"[x](java&#x09;script:alert(1))",
	"[x](\\javascript:alert(1))",
	"[x](vbscript:msgbox(1))",
	"[x](file:///etc/passwd)",
	"[x](data:text/html;base64,PHNjcmlwdD5hbGVydCgxKTwvc2NyaXB0Pg==)",
	"![x](data:image/png;base64,iVBORw0KGgo=)",
	"![x](data:image/svg+xml,<svg onload=alert(1)>)",
	"![x](javascript:alert(1))",
	"<javascript:alert(1)>",
	"<data:text/html,x>",
	"[x][r]\n\n[r]: javascript:alert(1)",
	"![x][r]\n\n[r]: data:image/gif;base64,R0lGOD",
	"<script>alert(1)</script>",
	"<img src=x onerror=alert(1)>",
	"<a href=\"javascript:alert(1)\">x</a>",
	"<div onclick=alert(1)>x</div>\n\n<style>*{}</style>",
	"<iframe src=https://evil.example></iframe>",
	"<svg/onload=alert(1)>",
	"![a\" onerror=\"alert(1)](https://img.example.com/a.png)",
	"![a](https://img.example.com/a.png \"t\\\" onload=\\\"alert(1)\")",
	"![a](https://img.example.com/a.png\"onerror=\"alert(1))",
	"[x](https://a.example.com \"a\\\" onmouseover=\\\"alert(1)\")",
	"[x](https://a.example.com/\"onmouseover=\"alert(1))",
	"[<img src=x onerror=alert(1)>](https://a.example.com)",
	"https://a.example.com/\"><script>alert(1)</script>",
	"https://a.example.com/'onmouseover='alert(1)'",
	"@<script>alert(1)</script>",
	"nsapp://x\"onclick=\"alert(1)",
	"[x](nsapp://vote\"onclick=\"alert(1))",
	"```\"><script>alert(1)</script>\ncode\n```",
	"```js\n</code></pre><script>alert(1)</script>\n```",
	"::: details <img src=x onerror=alert(1)>\nbody\n:::",
	":::: tabs\n::: tab-item <script>alert(1)</script>\nx\n:::\n::::",
	"> [!NOTE] <img src=x onerror=alert(1)>\n> body",
	":xhj001\" onerror=\"alert(1):",
	"| <script> | x |\n|---|---|\n| <img src=x onerror=1> | y |",
	"**<script>**alert(1)**</script>**",
	"`<script>alert(1)</script>`",
	"&lt;script&gt;alert(1)&lt;/script&gt;",
	"&#60;script&#62;alert(1)&#60;/script&#62;",
	"[x](//evil.example/%2F..)",
	"[x](https://www.nodeseek.com//evil.example/a)",
}

// checkSafe parses out and fails on script-capable markup: unexpected
// elements, event-handler attributes or URLs with a disallowed scheme.
func checkSafe(t *testing.T, in, out string) {
	t.Helper()
	doc, err := html.Parse(strings.NewReader(out))
	if err != nil {
		t.Fatalf("%q: %v", in, err)
	}
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode {
			switch n.Data {
			case "script", "style", "object", "embed", "form", "input", "base", "meta", "link":
				t.Errorf("%q: unexpected <%s> in %q", in, n.Data, out)
			}
			attrs := map[string]string{}
			for _, a := range n.Attr {
				attrs[a.Key] = a.Val
			}
			for _, a := range n.Attr {
				switch {
				case n.Data == "iframe" && a.Key == "onload" && a.Val == "resizeIframe(this)":
				case strings.HasPrefix(a.Key, "on"), a.Key == "style" && n.Data != "th" && n.Data != "td" && n.Data != "iframe", a.Key == "srcdoc":
					t.Errorf("%q: attribute %s=%q in %q", in, a.Key, a.Val, out)
				case a.Key == "href" && a.Val == "javascript://void(0)" && strings.HasPrefix(attrs["data-href"], "nsapp:"):
				case a.Key == "href", a.Key == "src", a.Key == "data-href":
					if !safeURL(a.Val) {
						t.Errorf("%q: unsafe %s=%q in %q", in, a.Key, a.Val, out)
					}
				}
			}
			if n.Data == "iframe" && !strings.HasPrefix(attrs["src"], "//player.bilibili.com/") {
				t.Errorf("%q: unexpected iframe in %q", in, out)
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(doc)
}

// safeURL mirrors how browsers read a scheme: leading C0/space is
// stripped and tab/newline removed anywhere.
func safeURL(u string) bool {
	u = strings.TrimLeft(u, "\x00\x01\x02\x03\x04\x05\x06\x07\x08\t\n\v\f\r ")
	u = strings.NewReplacer("\t", "", "\n", "", "\r", "").Replace(u)
	s := urlScheme(u)
	return s == "" || s == "http" || s == "https" || s == "mailto" || s == "nsapp"
}

func TestXSS(t *testing.T) {
	r := newRenderer(t, nil, 1)
	for _, in := range hostile {
		out, err := r.Render(in)
		if err != nil {
			continue // a render error stores nothing
		}
		checkSafe(t, in, out)
		lower := strings.ToLower(out)
		for _, bad := range []string{"<script", "<img src=x", "<svg/onload", "<svg onload", "<iframe src=https", `href="javascript:a`} {
			if strings.Contains(lower, bad) {
				t.Errorf("%q rendered %q (contains %q)", in, out, bad)
			}
		}
	}
}

func TestXSSSpecifics(t *testing.T) {
	r := newRenderer(t, nil, 1)
	tests := map[string]string{
		"[x](javascript:alert(1))":                               "<p>[x](javascript:alert(1))</p>\n",
		"![x](data:image/png;base64,AAA)":                        "<p>![x](data:image/png;base64,AAA)</p>\n",
		"<javascript:alert(1)>":                                  "<p>&lt;javascript:alert(1)&gt;</p>\n",
		"<script>alert(1)</script>":                              "<p>&lt;script&gt;alert(1)&lt;/script&gt;</p>\n",
		"![a\" onerror=\"alert(1)](https://i.example.com/a.png)": `<p><img src="https://i.example.com/a.png" alt="a&quot; onerror=&quot;alert(1)"></p>` + "\n",
		"[x](https://www.nodeseek.com//evil.example/a)":          `<p><a href="https://www.nodeseek.com//evil.example/a">x</a></p>` + "\n",
	}
	for in, want := range tests {
		got, err := r.Render(in)
		if err != nil || got != want {
			t.Errorf("%q\n got %q (%v)\nwant %q", in, got, err, want)
		}
	}
}
