package markdown

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/net/idna"
	"golang.org/x/net/publicsuffix"
)

// This file ports the parts of linkify-it 4 that the site's configuration
// uses: http(s)://, nsapp:// and protocol-relative // links, fuzzy links
// with a known TLD (no bare IPs, no e-mails), and @mentions.

type linkMatch struct {
	start, end int    // byte offsets in the scanned text
	url        string // href before normalisation
	text       string // text as written
	schema     string // "" for fuzzy links
}

func isZ(r rune) bool { return unicode.Is(unicode.Z, r) }
func isZPCc(r rune) bool {
	return unicode.Is(unicode.Z, r) || unicode.Is(unicode.P, r) || unicode.Is(unicode.Cc, r)
}
func isZCc(r rune) bool { return isZ(r) || unicode.Is(unicode.Cc, r) }
func isTextSep(r rune) bool {
	return r == '<' || r == '>' || r == '｜'
}

// pseudoLetter is any character that is not a separator, space,
// punctuation or control character.
func pseudoLetter(r rune) bool { return !isTextSep(r) && !isZPCc(r) }

func runeAt(s string, i int) rune {
	if i >= len(s) {
		return -1
	}
	r, _ := utf8.DecodeRuneInString(s[i:])
	return r
}

func runeBefore(s string, i int) rune {
	if i <= 0 {
		return -1
	}
	r, _ := utf8.DecodeLastRuneInString(s[:i])
	return r
}

// boundaryBefore: a link may start at i if it is the start of the text or
// the preceding character is a space/punctuation (but not .:/-_@).
func boundaryBefore(s string, i int) bool {
	if i == 0 {
		return true
	}
	r := runeBefore(s, i)
	if strings.ContainsRune(".:/-_@", r) {
		return false
	}
	return strings.ContainsRune("$+<=>^`|｜", r) || isZPCc(r)
}

// linkify returns the links in s, left to right.
func linkify(s string) []linkMatch {
	var out []linkMatch
	shift := 0
	// The next schema match is cached (as an absolute offset): scanning the
	// same text again after each fuzzy link would be quadratic. Only the new
	// tail start, which now counts as a boundary, needs a fresh look.
	var next linkMatch
	haveNext, cached := false, false
	for shift < len(s) {
		tail := s[shift:]
		var sm linkMatch
		var sok bool
		if cached && (!haveNext || next.start >= shift) {
			if m, ok := schemaScan(tail, 0, 1); ok {
				sm, sok = m, true
			} else if haveNext {
				sm, sok = next, true
				sm.start -= shift
				sm.end -= shift
			}
		} else {
			sm, sok = schemaScan(tail, 0, len(tail))
		}
		next, haveNext, cached = sm, sok, true
		next.start += shift
		next.end += shift
		m, ok := sm, sok
		if fm, fok := fuzzySearch(tail, ifElse(sok, sm.start, len(tail))); fok {
			m, ok = fm, true
		}
		if !ok {
			break
		}
		m.start += shift
		m.end += shift
		out = append(out, m)
		shift = m.end
	}
	return out
}

func ifElse(c bool, a, b int) int {
	if c {
		return a
	}
	return b
}

var schemas = []string{"http:", "https:", "//", "nsapp:", "@"}

// schemaScan finds the first schema link starting in s[from:to].
func schemaScan(s string, from, to int) (linkMatch, bool) {
	for i := from; i < to; {
		if !boundaryBefore(s, i) {
			_, n := utf8.DecodeRuneInString(s[i:])
			i += n
			continue
		}
		matched := ""
		for _, sc := range schemas {
			if len(s)-i >= len(sc) && strings.EqualFold(s[i:i+len(sc)], sc) {
				matched = sc
				break
			}
		}
		if matched == "" {
			_, n := utf8.DecodeRuneInString(s[i:])
			i += n
			continue
		}
		pos := i + len(matched)
		var n int
		switch matched {
		case "http:", "https:", "nsapp:":
			n = matchHTTP(s[pos:])
		case "//":
			if pos >= 3 && (s[pos-3] == ':' || s[pos-3] == '/') {
				n = 0
			} else {
				n = matchNoHTTP(s[pos:])
			}
		case "@":
			n = matchMention(s[pos:])
		}
		if n > 0 {
			m := linkMatch{start: i, end: pos + n, schema: strings.ToLower(matched), text: s[i : pos+n]}
			m.url = m.text
			if matched == "@" {
				m.url = "https://www.nodeseek.com/member?t=" + encodeURIComponent(m.text[1:])
			}
			return m, true
		}
		i = pos
	}
	return linkMatch{}, false
}

// matchMention mirrors /^[一-龥a-zA-Z0-9-]{2,15}/.
func matchMention(s string) int {
	n, count := 0, 0
	for count < 15 {
		r, size := utf8.DecodeRuneInString(s[n:])
		if size == 0 || !(r >= 0x4e00 && r <= 0x9fa5 || r < 0x80 && (isAlnum(byte(r)) || r == '-')) {
			break
		}
		n += size
		count++
	}
	if count < 2 {
		return 0
	}
	return n
}

// matchHTTP: tail after "http:" must be //auth?host port? terminator path.
func matchHTTP(s string) int {
	if !strings.HasPrefix(s, "//") {
		return 0
	}
	if n := matchAuthHost(s[2:], false); n > 0 {
		return 2 + n
	}
	return 0
}

// matchNoHTTP: protocol-relative links need a dotted host.
func matchNoHTTP(s string) int {
	return matchAuthHost(s, true)
}

func matchAuthHost(s string, needDot bool) int {
	// with auth first (regex tries the optional group greedily), then without
	if a := matchAuth(s); a > 0 {
		if n := matchHostPortPath(s[a:], needDot); n > 0 {
			return a + n
		}
	}
	return matchHostPortPath(s, needDot)
}

// matchAuth matches (?:(?!ZCc|[@/\[\]()]).)+@
func matchAuth(s string) int {
	n := 0
	for n < len(s) {
		r, size := utf8.DecodeRuneInString(s[n:])
		if isZCc(r) || strings.ContainsRune("@/[]()", r) {
			break
		}
		n += size
	}
	if n > 0 && n < len(s) && s[n] == '@' {
		return n + 1
	}
	return 0
}

func matchHostPortPath(s string, needDot bool) int {
	labels, n := scanLabels(s)
	if len(labels) == 0 {
		return 0
	}
	if needDot {
		if len(labels) < 2 || !rootLabel(labels[len(labels)-1]) {
			return 0
		}
	}
	return finishHost(s, n)
}

// scanLabels reads dot-separated domain labels; it returns the labels and
// the byte length consumed. It stops before a dot that is not followed by
// a valid label.
func scanLabels(s string) ([]string, int) {
	var labels []string
	n := 0
	for {
		l := scanLabel(s[n:])
		if l == 0 {
			break
		}
		labels = append(labels, s[n:n+l])
		n += l
		if n < len(s) && s[n] == '.' && scanLabel(s[n+1:]) > 0 {
			n++
			continue
		}
		break
	}
	return labels, n
}

// scanLabel matches src_domain: xn--[a-z0-9-]{1,59} | pseudo(-|pseudo){0,61}pseudo | pseudo
func scanLabel(s string) int {
	if len(s) > 4 && strings.EqualFold(s[:4], "xn--") {
		n := 4
		for n < len(s) && n < 63 && (isAlnum(s[n]) || s[n] == '-') {
			n++
		}
		if n > 4 && (n == len(s) || !pseudoLetter(runeAt(s, n)) && s[n] != '-') {
			return n
		}
	}
	n, count, lastPseudo := 0, 0, 0
	for n < len(s) {
		r, size := utf8.DecodeRuneInString(s[n:])
		if r == '-' {
			if count == 0 {
				return 0
			}
		} else if !pseudoLetter(r) {
			break
		}
		n += size
		count++
		if r != '-' {
			lastPseudo = n
		}
		if count > 63 {
			return 0
		}
	}
	if n != lastPseudo {
		// label may not end with '-', and the regex cannot stop inside a
		// run of hyphens followed by a letter, so this position fails.
		return 0
	}
	return n
}

// rootLabel matches src_domain_root: xn--… or 1-63 pseudo letters (no hyphen).
func rootLabel(l string) bool {
	if len(l) > 4 && strings.EqualFold(l[:4], "xn--") {
		return true
	}
	return !strings.Contains(l, "-") && utf8.RuneCountInString(l) <= 63
}

// finishHost applies src_port, src_host_terminator and src_path after a
// host that ends at s[n].
func finishHost(s string, n int) int {
	// try the longest valid port first, then shorter ones, then none
	if n < len(s) && s[n] == ':' {
		d := 0
		for n+1+d < len(s) && d < 5 && s[n+1+d] >= '0' && s[n+1+d] <= '9' {
			d++
		}
		for k := d; k >= 1; k-- {
			p := s[n+1 : n+1+k]
			if !validPort(p) {
				continue
			}
			if hostTerminated(s, n+1+k) {
				return n + 1 + k + matchPath(s[n+1+k:])
			}
		}
	}
	if hostTerminated(s, n) {
		return n + matchPath(s[n:])
	}
	return 0
}

func validPort(p string) bool {
	// 6(?:[0-4]\d{3}|5(?:[0-4]\d{2}|5(?:[0-2]\d|3[0-5])))|[1-5]?\d{1,4}
	if len(p) == 5 {
		if p[0] >= '1' && p[0] <= '5' {
			return true
		}
		return p[0] == '6' && p <= "65535"
	}
	return len(p) >= 1 && len(p) <= 4
}

// hostTerminated implements (?=$|[><｜]|ZPCc)(?!-|_|:\d|\.-|\.(?!$|ZPCc))
func hostTerminated(s string, i int) bool {
	if i >= len(s) {
		return true
	}
	r := runeAt(s, i)
	if !isTextSep(r) && !isZPCc(r) {
		return false
	}
	switch r {
	case '-', '_':
		return false
	case ':':
		if i+1 < len(s) && s[i+1] >= '0' && s[i+1] <= '9' {
			return false
		}
	case '.':
		if i+1 < len(s) {
			if s[i+1] == '-' {
				return false
			}
			if !isZPCc(runeAt(s, i+1)) {
				return false
			}
		}
	}
	return true
}

// matchPath implements src_path.
func matchPath(s string) int {
	if s == "" {
		return 0
	}
	if !strings.ContainsRune("/?#", rune(s[0])) {
		return 0
	}
	n := 1
	first := true
	for n < len(s) {
		k := pathStep(s, n)
		if k == 0 {
			break
		}
		n += k
		first = false
	}
	if first {
		if s[0] == '/' {
			return 1
		}
		return 0
	}
	return n
}

// zccOrEnd reports whether position i is the end or a space/control char.
func zccOrEnd(s string, i int) bool {
	return i >= len(s) || isZCc(runeAt(s, i))
}

func pathStep(s string, i int) int {
	r, size := utf8.DecodeRuneInString(s[i:])
	if isZCc(r) || isTextSep(r) {
		return 0
	}
	if !strings.ContainsRune("()[]{}.,\"'?!-;", r) {
		return size
	}
	closing := func(open, close byte, min int) int {
		j := i + 1
		for j < len(s) {
			c, sz := utf8.DecodeRuneInString(s[j:])
			if isZCc(c) || c == rune(close) {
				break
			}
			j += sz
		}
		if j < len(s) && s[j] == close && j-(i+1) >= min {
			return j + 1 - i
		}
		return 0
	}
	switch r {
	case '[':
		return closing('[', ']', 0)
	case '(':
		return closing('(', ')', 0)
	case '{':
		return closing('{', '}', 0)
	case '"':
		return closing('"', '"', 1)
	case '\'':
		if k := closing('\'', '\'', 1); k > 0 {
			return k
		}
		if i+1 < len(s) {
			if nr := runeAt(s, i+1); pseudoLetter(nr) || nr == '-' {
				return 1
			}
		}
		return 0
	case '.':
		j := i
		for j < len(s) && s[j] == '.' {
			j++
		}
		if j-i >= 2 && j < len(s) && (isAlnum(s[j]) || s[j] == '%' || s[j] == '/' || s[j] == '&') {
			return j + 1 - i
		}
		if zccOrEnd(s, i+1) || s[i+1] == '.' {
			return 0
		}
		return 1
	case '-':
		j := i
		for j < len(s) && s[j] == '-' {
			j++
		}
		return j - i
	case ',', ';':
		if zccOrEnd(s, i+1) {
			return 0
		}
		return 1
	case '!':
		j := i
		for j < len(s) && s[j] == '!' {
			j++
		}
		if zccOrEnd(s, j) {
			return 0
		}
		return j - i
	case '?':
		if zccOrEnd(s, i+1) || s[i+1] == '?' {
			return 0
		}
		return 1
	}
	return 0
}

// fuzzySearch finds the first schema-less link that starts before limit.
func fuzzySearch(s string, limit int) (linkMatch, bool) {
	for i := 0; i < limit; {
		_, size := utf8.DecodeRuneInString(s[i:])
		if boundaryBefore(s, i) && !strings.ContainsRune("$+<=>^`|｜", runeAt(s, i)) {
			if n := matchFuzzy(s[i:]); n > 0 {
				return linkMatch{start: i, end: i + n, text: s[i : i+n], url: "http://" + s[i:i+n]}, true
			}
		}
		i += size
	}
	return linkMatch{}, false
}

func matchFuzzy(s string) int {
	labels, n := scanLabels(s)
	if len(labels) < 2 || !isTLD(labels[len(labels)-1]) {
		return 0
	}
	return finishHost(s, n)
}

// isTLD reports whether l is a top-level domain in the public suffix list
// (linkify-it uses the IANA list; xn-- labels are always accepted).
func isTLD(l string) bool {
	l = strings.ToLower(l)
	if strings.HasPrefix(l, "xn--") {
		return true
	}
	if !isASCII(l) {
		a, err := idna.Punycode.ToASCII(l)
		if err != nil {
			return false
		}
		l = a
	}
	for i := 0; i < len(l); i++ {
		if !isAlnum(l[i]) && l[i] != '-' {
			return false
		}
	}
	// wildcard rules (e.g. *.ck) make "x.<tld>" itself a suffix
	suffix, icann := publicsuffix.PublicSuffix("x." + l)
	return icann && (suffix == l || suffix == "x."+l)
}
