package app

import (
	"reflect"
	"strings"
	"testing"
)

func TestIndexTerms(t *testing.T) {
	got := indexTerms("小鸡VPS测评，Caddy 2.7！")
	want := []string{"小", "小鸡", "鸡", "vps", "测", "测评", "评", "caddy", "2", "7"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("indexTerms = %q, want %q", got, want)
	}
	// full-width letters are folded by NFKC
	if got := indexTerms("ＶＰＳ"); !reflect.DeepEqual(got, []string{"vps"}) {
		t.Fatalf("full-width: %q", got)
	}
}

func TestSearchQuery(t *testing.T) {
	cases := map[string]string{
		"":              "",
		"   ":           "",
		"小鸡":            `'小鸡'`,
		"鸡":             `'鸡'`,
		"小鸡快跑":          `'小鸡' & '鸡快' & '快跑'`,
		"caddy 反代":      `'caddy':* & '反代'`,
		"docker -日志":    `'docker':* & !('日志')`,
		"nginx OR caddy": `('nginx':* | 'caddy':*)`,
		"it's":          `'it':* & 's'`,
		"!!! ???":       "",
	}
	for in, want := range cases {
		if got := searchQuery(in); got != want {
			t.Errorf("searchQuery(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestTsvectorLiteral(t *testing.T) {
	got := tsvectorLiteral("鸡 鸡", "A")
	if got != `'鸡':1A,2A` {
		t.Fatalf("tsvectorLiteral = %q", got)
	}
	// quotes in lexemes cannot appear (tokens are letters/digits), but the
	// quoting helper must still be safe
	if q := quoteLexeme(`a'b\c`); q != `'a''b\\c'` {
		t.Fatalf("quoteLexeme = %q", q)
	}
	if strings.Contains(tsvectorLiteral("Robert'); DROP TABLE posts;--", ""), ";") {
		t.Fatal("punctuation leaked into tsvector")
	}
}
