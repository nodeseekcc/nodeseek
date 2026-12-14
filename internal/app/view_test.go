package app

import "testing"

func TestSnippetText(t *testing.T) {
	cases := map[string]string{
		`<p>这是<strong>正文</strong>，带一个表情 <img class="sticker" src="/x.png"></p>` + "\n" + `<p>提一下 <a href="/space/1">@清风徐来</a></p>`: "这是正文，带一个表情 提一下 @清风徐来",
		`<ul><li>one</li><li>two &amp; three</li></ul>`: "one two & three",
	}
	for in, want := range cases {
		if got := snippetText(in); got != want {
			t.Errorf("snippetText(%q) = %q, want %q", in, got, want)
		}
	}
}
