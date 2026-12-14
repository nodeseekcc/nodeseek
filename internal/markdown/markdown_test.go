package markdown

import (
	"encoding/json"
	"errors"
	"flag"
	"os"
	"strings"
	"testing"
)

var update = flag.Bool("update", false, "rewrite the html of testdata/golden.json")

func newRenderer(t *testing.T, hosts []string, size int) *Renderer {
	t.Helper()
	r, err := New(hosts, size)
	if errors.Is(err, ErrNoPlugins) {
		t.Skip(err)
	}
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
		":xhj020:":                        `<p><img class="sticker" src="/static/image/sticker/xhj/020.gif" loading="lazy" alt="xhj020"></p>` + "\n",
		"@小号 hi":                          `<p><a href="/member?t=%E5%B0%8F%E5%8F%B7">@小号</a> hi</p>` + "\n",
		"[a](https://example.com/a?b=c&d=e)": `<p><a href="/jump?to=https%3A%2F%2Fexample.com%2Fa%3Fb%3Dc%26d%3De" target="_blank">a</a></p>` + "\n",
		"https://www.nodeseek.com/post-1-1": `<p><a href="/post-1-1">https://www.nodeseek.com/post-1-1</a></p>` + "\n",
		"# t":                              "<h2>t</h2>\n",
		"nsapp://vote?id=12":               `<p><a href="javascript://void(0)" data-href="nsapp://vote?id=12">nsapp://vote?id=12</a></p>` + "\n",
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
	if _, err := r.Render("[x](https://)"); err == nil || !strings.Contains(err.Error(), "Invalid URL") {
		t.Errorf("expected Invalid URL error, got %v", err)
	}
}
