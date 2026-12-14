package app

import (
	"context"
	"fmt"
	"log"
	"sort"
	"strings"
	"time"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

// Full-text search.
//
// PostgreSQL's built-in parsers do not segment Chinese, so the application
// builds the tsvector itself: CJK runs become single characters plus
// overlapping bigrams (like pg_bigm), other letter/digit runs become
// lower-cased words. Queries use the same tokenizer; a CJK query term of two
// or more characters is matched by all of its bigrams, Latin words match as
// prefixes. Vectors are stored as tsvector literals so no text-search
// configuration or extension is needed.

const (
	maxIndexTerms   = 20000
	maxTermBytes    = 120
	maxPositionsPer = 64
)

func isCJK(r rune) bool {
	return unicode.Is(unicode.Han, r) || unicode.Is(unicode.Hiragana, r) || unicode.Is(unicode.Katakana, r) || unicode.Is(unicode.Hangul, r)
}

// token is one run of text: a CJK run or a word.
type token struct {
	text string
	cjk  bool
}

func tokenize(s string) []token {
	s = strings.ToLower(norm.NFKC.String(s))
	var out []token
	var cur []rune
	curCJK := false
	flush := func() {
		if len(cur) > 0 {
			out = append(out, token{string(cur), curCJK})
			cur = cur[:0]
		}
	}
	for _, r := range s {
		switch {
		case isCJK(r):
			if !curCJK {
				flush()
			}
			curCJK = true
			cur = append(cur, r)
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			if curCJK {
				flush()
			}
			curCJK = false
			cur = append(cur, r)
		default:
			flush()
		}
	}
	flush()
	return out
}

// indexTerms returns the lexemes of s in document order.
func indexTerms(s string) []string {
	var terms []string
	for _, t := range tokenize(s) {
		if !t.cjk {
			if len(t.text) <= maxTermBytes {
				terms = append(terms, t.text)
			}
			continue
		}
		rs := []rune(t.text)
		for i := range rs {
			terms = append(terms, string(rs[i]))
			if i+1 < len(rs) {
				terms = append(terms, string(rs[i:i+2]))
			}
		}
		if len(terms) >= maxIndexTerms {
			break
		}
	}
	if len(terms) > maxIndexTerms {
		terms = terms[:maxIndexTerms]
	}
	return terms
}

// tsvectorLiteral builds a tsvector input string with positions (and an
// optional weight letter) for the given text.
func tsvectorLiteral(s string, weight string) string {
	pos := map[string][]int{}
	var order []string
	for i, t := range indexTerms(s) {
		p := i + 1
		if p > 16383 {
			p = 16383
		}
		if _, ok := pos[t]; !ok {
			order = append(order, t)
		}
		if len(pos[t]) < maxPositionsPer {
			pos[t] = append(pos[t], p)
		}
	}
	sort.Strings(order)
	var b strings.Builder
	for i, t := range order {
		if i > 0 {
			b.WriteByte(' ')
		}
		b.WriteString(quoteLexeme(t))
		b.WriteByte(':')
		for j, p := range pos[t] {
			if j > 0 {
				b.WriteByte(',')
			}
			fmt.Fprintf(&b, "%d%s", p, weight)
		}
	}
	return b.String()
}

func quoteLexeme(t string) string {
	return "'" + strings.NewReplacer(`\`, `\\`, `'`, `''`).Replace(t) + "'"
}

// searchQuery turns user input into a tsquery literal. Supported syntax:
// space-separated terms (AND), "OR" between terms, and a leading "-" to
// exclude a term. It returns "" when nothing searchable remains.
func searchQuery(input string) string {
	var groups [][]string // OR-groups joined by AND
	var negs []string
	orNext := false
	for _, field := range strings.Fields(input) {
		if field == "OR" || field == "|" {
			orNext = len(groups) > 0
			continue
		}
		neg := strings.HasPrefix(field, "-") && len(field) > 1
		if neg {
			field = field[1:]
		}
		expr := termQuery(field)
		if expr == "" {
			continue
		}
		if neg {
			negs = append(negs, "!("+expr+")")
			continue
		}
		if orNext {
			groups[len(groups)-1] = append(groups[len(groups)-1], expr)
		} else {
			groups = append(groups, []string{expr})
		}
		orNext = false
		if len(groups) >= 12 {
			break
		}
	}
	if len(groups) == 0 {
		return ""
	}
	var parts []string
	for _, g := range groups {
		if len(g) == 1 {
			parts = append(parts, g[0])
		} else {
			parts = append(parts, "("+strings.Join(g, " | ")+")")
		}
	}
	parts = append(parts, negs...)
	return strings.Join(parts, " & ")
}

// termQuery converts one user term (which may mix scripts, e.g. "VPS测评")
// into an AND of lexemes.
func termQuery(s string) string {
	var lex []string
	for _, t := range tokenize(s) {
		if !t.cjk {
			if len(t.text) > maxTermBytes {
				continue
			}
			l := quoteLexeme(t.text)
			if len([]rune(t.text)) >= 2 {
				l += ":*"
			}
			lex = append(lex, l)
			continue
		}
		rs := []rune(t.text)
		if len(rs) == 1 {
			lex = append(lex, quoteLexeme(t.text))
			continue
		}
		for i := 0; i+1 < len(rs); i++ {
			lex = append(lex, quoteLexeme(string(rs[i:i+2])))
		}
	}
	if len(lex) == 0 {
		return ""
	}
	return strings.Join(lex, " & ")
}

// highlightTerms returns the plain words of a query, for client-side marking.
func highlightTerms(input string) []string {
	var out []string
	for _, f := range strings.Fields(input) {
		if f == "OR" || f == "|" || strings.HasPrefix(f, "-") {
			continue
		}
		out = append(out, f)
	}
	return out
}

// ---- indexer -------------------------------------------------------------

// kickIndexer asks the background indexer to run soon.
func (a *App) kickIndexer() {
	select {
	case a.indexKick <- struct{}{}:
	default:
	}
}

// runIndexer fills search_vec for rows where it is NULL (new or edited).
func (a *App) runIndexer(ctx context.Context) {
	t := time.NewTicker(10 * time.Second)
	defer t.Stop()
	for {
		for {
			n, err := a.indexBatch(ctx)
			if err != nil {
				if ctx.Err() == nil {
					log.Printf("indexer: %v", err)
				}
				break
			}
			if n == 0 {
				break
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		case <-a.indexKick:
			time.Sleep(300 * time.Millisecond) // let the writing transaction commit
		}
	}
}

func (a *App) indexBatch(ctx context.Context) (int, error) {
	n := 0
	rows, err := a.db.Query(ctx, `SELECT p.id, p.title, COALESCE(c.markdown,'') FROM posts p
		LEFT JOIN comments c ON c.post_id=p.id AND c.floor=0 WHERE p.search_vec IS NULL ORDER BY p.id LIMIT 200`)
	if err != nil {
		return 0, err
	}
	type doc struct {
		id          int64
		title, body string
	}
	var posts []doc
	for rows.Next() {
		var d doc
		if err := rows.Scan(&d.id, &d.title, &d.body); err != nil {
			rows.Close()
			return 0, err
		}
		posts = append(posts, d)
	}
	rows.Close()
	for _, d := range posts {
		if _, err := a.db.Exec(ctx, `UPDATE posts SET search_vec = setweight($2::tsvector,'A') || $3::tsvector WHERE id=$1`,
			d.id, tsvectorLiteral(d.title, ""), tsvectorLiteral(d.body, "")); err != nil {
			return n, fmt.Errorf("post %d: %w", d.id, err)
		}
		n++
	}

	rows, err = a.db.Query(ctx, `SELECT id, markdown FROM comments WHERE search_vec IS NULL ORDER BY id LIMIT 500`)
	if err != nil {
		return n, err
	}
	var comments []doc
	for rows.Next() {
		var d doc
		if err := rows.Scan(&d.id, &d.body); err != nil {
			rows.Close()
			return n, err
		}
		comments = append(comments, d)
	}
	rows.Close()
	for _, d := range comments {
		if _, err := a.db.Exec(ctx, `UPDATE comments SET search_vec=$2::tsvector WHERE id=$1`, d.id, tsvectorLiteral(d.body, "")); err != nil {
			return n, fmt.Errorf("comment %d: %w", d.id, err)
		}
		n++
	}
	return n, nil
}
