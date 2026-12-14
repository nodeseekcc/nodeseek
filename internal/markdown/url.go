package markdown

import (
	"errors"
	"strconv"
	"strings"
	"unicode/utf8"

	"golang.org/x/net/idna"
)

// errInvalidURL is what the link rewriter reports for hrefs a browser
// could not parse (e.g. `[x](https://)`), mirroring `new URL()` throwing.
var errInvalidURL = errors.New("Invalid URL")

// allowedSchemes are the only schemes an href or src may carry; anything
// without a scheme is relative and also allowed.
var allowedSchemes = map[string]bool{"http": true, "https": true, "mailto": true, "nsapp": true}

// urlScheme returns the lower-cased scheme of s, or "" for relative URLs.
func urlScheme(s string) string {
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z':
		case i > 0 && (c >= '0' && c <= '9' || c == '+' || c == '-' || c == '.'):
		case i > 0 && c == ':':
			return strings.ToLower(s[:i])
		default:
			return ""
		}
	}
	return ""
}

// urlAllowed reports whether a normalised URL may be put in href/src.
func urlAllowed(normalized string) bool {
	s := urlScheme(normalized)
	return s == "" || allowedSchemes[s]
}

// hostSpan locates the host of an absolute or scheme-relative URL whose
// hostname should be IDNA-recoded (http, https, mailto, or no scheme).
func hostSpan(s string) (start, end int, ok bool) {
	scheme := urlScheme(s)
	rest := 0
	switch scheme {
	case "http", "https", "mailto":
		rest = len(scheme) + 1
	case "":
	default:
		return 0, 0, false
	}
	if strings.HasPrefix(s[rest:], "//") {
		rest += 2
	} else if scheme != "mailto" {
		return 0, 0, false
	}
	end = len(s)
	if i := strings.IndexAny(s[rest:], "/?#"); i >= 0 {
		end = rest + i
	}
	start = rest
	if i := strings.LastIndexByte(s[rest:end], '@'); i >= 0 {
		start = rest + i + 1
	}
	// strip :port
	if i := strings.LastIndexByte(s[start:end], ':'); i >= 0 {
		if _, err := strconv.Atoi(s[start+i+1 : end]); err == nil || start+i+1 == end {
			end = start + i
		}
	}
	return start, end, start < end
}

// normalizeLink mirrors markdown-it's normalizeLink: IDNA-encode the host
// and percent-encode everything outside the URL-safe set (existing %XX
// escapes are kept).
func normalizeLink(s string) string {
	s = strings.TrimSpace(s)
	if a, b, ok := hostSpan(s); ok && !isASCII(s[a:b]) {
		if h, err := idna.Punycode.ToASCII(s[a:b]); err == nil {
			s = s[:a] + h + s[b:]
		}
	}
	return mdurlEncode(s)
}

// normalizeLinkText mirrors markdown-it's normalizeLinkText (shown text of
// autolinks): punycode hosts and percent escapes are decoded for display.
func normalizeLinkText(s string) string {
	s = strings.TrimSpace(s)
	if a, b, ok := hostSpan(s); ok && strings.Contains(strings.ToLower(s[a:b]), "xn--") {
		if h, err := idna.Punycode.ToUnicode(s[a:b]); err == nil {
			s = s[:a] + h + s[b:]
		}
	}
	return mdurlDecode(s, ";/?:@&=+$,#%")
}

func isASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			return false
		}
	}
	return true
}

const upperHex = "0123456789ABCDEF"

func isHex(c byte) bool {
	return c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F'
}

func unhex(c byte) byte {
	switch {
	case c >= '0' && c <= '9':
		return c - '0'
	case c >= 'a' && c <= 'f':
		return c - 'a' + 10
	}
	return c - 'A' + 10
}

func isAlnum(c byte) bool {
	return c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}

// mdurlEncode is mdurl.encode with its default safe set and keepEscaped.
func mdurlEncode(s string) string {
	const safe = ";/?:@&=+$,-_.!~*'()#"
	var b strings.Builder
	for i := 0; i < len(s); {
		c := s[i]
		if c == '%' && i+2 < len(s) && isHex(s[i+1]) && isHex(s[i+2]) {
			b.WriteString(s[i : i+3])
			i += 3
			continue
		}
		if c < 0x80 {
			if isAlnum(c) || strings.IndexByte(safe, c) >= 0 {
				b.WriteByte(c)
			} else {
				b.WriteByte('%')
				b.WriteByte(upperHex[c>>4])
				b.WriteByte(upperHex[c&15])
			}
			i++
			continue
		}
		r, size := utf8.DecodeRuneInString(s[i:])
		var buf [4]byte
		n := utf8.EncodeRune(buf[:], r) // invalid bytes become U+FFFD
		for _, x := range buf[:n] {
			b.WriteByte('%')
			b.WriteByte(upperHex[x>>4])
			b.WriteByte(upperHex[x&15])
		}
		i += size
	}
	return b.String()
}

// mdurlDecode decodes %XX sequences except those that decode to one of the
// characters in keep. Invalid UTF-8 sequences are left encoded.
func mdurlDecode(s, keep string) string {
	if !strings.Contains(s, "%") {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); {
		if s[i] != '%' || i+2 >= len(s) || !isHex(s[i+1]) || !isHex(s[i+2]) {
			b.WriteByte(s[i])
			i++
			continue
		}
		// collect the run of escapes
		j := i
		var raw []byte
		for j+2 < len(s) && s[j] == '%' && isHex(s[j+1]) && isHex(s[j+2]) {
			raw = append(raw, unhex(s[j+1])<<4|unhex(s[j+2]))
			j += 3
		}
		for k := 0; k < len(raw); {
			c := raw[k]
			if c < 0x80 {
				if strings.IndexByte(keep, c) >= 0 || c < 0x20 || c == 0x7f {
					b.WriteString(s[i+3*k : i+3*k+3])
				} else {
					b.WriteByte(c)
				}
				k++
				continue
			}
			r, size := utf8.DecodeRune(raw[k:])
			if r == utf8.RuneError && size <= 1 {
				b.WriteString(s[i+3*k : i+3*k+3])
				k++
				continue
			}
			b.WriteRune(r)
			k += size
		}
		i = j
	}
	return b.String()
}

// encodeURIComponent matches the JavaScript function of the same name.
func encodeURIComponent(s string) string {
	const safe = "-_.!~*'()"
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		if isAlnum(c) || strings.IndexByte(safe, c) >= 0 {
			b.WriteByte(c)
			continue
		}
		b.WriteByte('%')
		b.WriteByte(upperHex[c>>4])
		b.WriteByte(upperHex[c&15])
	}
	return b.String()
}

var specialSchemes = map[string]string{"http": "80", "https": "443", "ws": "80", "wss": "443", "ftp": "21"}

// parsedURL is the part of a WHATWG URL the link rewriter needs.
type parsedURL struct {
	scheme string
	host   string // lower-cased, with :port unless it is the default
	rest   int    // offset in the input where path/query/fragment start; -1 if there is no authority
}

// parseURL resolves href against https://www.nodeseek.com/ the way
// `new URL(href, base)` does, failing in the same situations that matter
// here: special schemes with an empty or malformed host, or a bad port.
func parseURL(href string) (parsedURL, error) {
	scheme := urlScheme(href)
	i := 0
	if scheme == "" {
		if !strings.HasPrefix(href, "//") {
			return parsedURL{scheme: "https", host: "www.nodeseek.com", rest: -1}, nil
		}
		scheme = "https"
	} else {
		i = len(scheme) + 1
	}
	defPort, special := specialSchemes[scheme]
	if special {
		for i < len(href) && href[i] == '/' {
			i++
		}
	} else {
		if !strings.HasPrefix(href[i:], "//") {
			return parsedURL{scheme: scheme, rest: -1}, nil
		}
		i += 2
	}
	end := len(href)
	if j := strings.IndexAny(href[i:], "/?#"); j >= 0 {
		end = i + j
	}
	auth := href[i:end]
	if j := strings.LastIndexByte(auth, '@'); j >= 0 {
		auth = auth[j+1:]
	}
	host, port := auth, ""
	if j := strings.LastIndexByte(auth, ':'); j >= 0 && !strings.Contains(auth[j:], "]") {
		host, port = auth[:j], auth[j+1:]
	}
	if port != "" {
		n, err := strconv.Atoi(port)
		if err != nil || n < 0 || n > 65535 || strings.TrimLeft(port, "0123456789") != "" {
			return parsedURL{}, errInvalidURL
		}
		port = strconv.Itoa(n)
		if port == defPort {
			port = ""
		}
	}
	if special {
		h, ok := validHost(host)
		if !ok {
			return parsedURL{}, errInvalidURL
		}
		host = h
	} else {
		host = strings.ToLower(host)
	}
	if port != "" {
		host += ":" + port
	}
	return parsedURL{scheme: scheme, host: host, rest: end}, nil
}

// validHost percent-decodes and IDNA-maps a special-scheme host, rejecting
// the forbidden code points of the URL standard.
func validHost(h string) (string, bool) {
	if h == "" {
		return "", false
	}
	if strings.HasPrefix(h, "[") {
		return strings.ToLower(h), strings.HasSuffix(h, "]") && len(h) > 2
	}
	d := mdurlDecode(h, "")
	for _, r := range d {
		if r < 0x21 || r == 0x7f || strings.ContainsRune("#%/:<>?@[\\]^|", r) {
			return "", false
		}
	}
	a, err := idna.Lookup.ToASCII(d)
	if err != nil {
		a, err = idna.Punycode.ToASCII(strings.ToLower(d))
		if err != nil {
			return "", false
		}
	}
	return strings.ToLower(a), a != ""
}
