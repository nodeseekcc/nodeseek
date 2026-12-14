package markdown

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"unicode"

	"github.com/yuin/goldmark-emoji/definition"
)

// stickerGroups are the sub-directories of the sticker dir that are scanned.
var stickerGroups = []string{"ac", "xhj", "yct", "emoji", "app"}

var stickerName = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

type sticker struct {
	group, base, file string
	video             bool
}

// loadStickers maps ":<group><basename>:" codes to files under
// dir/<group>/. A missing directory yields no stickers.
func loadStickers(dir string) map[string]sticker {
	out := map[string]sticker{}
	if dir == "" {
		return out
	}
	for _, g := range stickerGroups {
		entries, err := os.ReadDir(filepath.Join(dir, g))
		if err != nil {
			continue
		}
		names := make([]string, 0, len(entries))
		for _, e := range entries {
			if !e.IsDir() {
				names = append(names, e.Name())
			}
		}
		sort.Strings(names) // deterministic choice if a code has several files
		for _, name := range names {
			ext := filepath.Ext(name)
			base := strings.TrimSuffix(name, ext)
			if i := strings.IndexByte(base, '.'); i >= 0 {
				base = base[:i]
			}
			if !stickerName.MatchString(base) {
				continue
			}
			code := g + base
			video := false
			switch strings.ToLower(ext) {
			case ".webm", ".mov", ".mp4":
				video = true
			case ".png", ".gif", ".jpg", ".jpeg", ".webp", ".svg", ".avif":
			default:
				continue
			}
			if old, ok := out[code]; ok && (old.video || !video) {
				continue
			}
			out[code] = sticker{group: g, base: base, file: name, video: video}
		}
	}
	return out
}

func (s sticker) html() string {
	if s.video {
		src := "/static/image/sticker/" + s.group + "/" + s.base
		return "<video autoplay loop muted playsinline\n    class=\"sticker\" width=\"100\" height=\"100\"\n>\n" +
			"    <source src=\"" + escapeHTML(src) + ".webm\" type='video/webm; codecs=\"vp9\"'>\n" +
			"    <source src=\"" + escapeHTML(src) + ".mov\"  type='video/mp4; codecs=\"hvc1\"'>\n</video>"
	}
	return `<img class="sticker" src="` + escapeHTML("/static/image/sticker/"+s.group+"/"+s.file) +
		`" loading="lazy" alt="` + escapeHTML(s.group+s.base) + `">`
}

var emojiDefs = definition.Github()

// emojiShortcuts are markdown-it-emoji's text emoticons.
var emojiShortcuts = map[string]string{}

func init() {
	for name, list := range map[string][]string{
		"angry":            {">:(", ">:-("},
		"blush":            {`:")`, `:-")`},
		"broken_heart":     {"</3", `<\3`},
		"confused":         {":/", ":-/"},
		"cry":              {":'(", ":'-(", ":,(", ":,-("},
		"frowning":         {":(", ":-("},
		"heart":            {"<3"},
		"imp":              {"]:(", "]:-("},
		"innocent":         {"o:)", "O:)", "o:-)", "O:-)", "0:)", "0:-)"},
		"joy":              {":')", ":'-)", ":,)", ":,-)", ":'D", ":'-D", ":,D", ":,-D"},
		"kissing":          {":*", ":-*"},
		"laughing":         {"x-)", "X-)"},
		"neutral_face":     {":|", ":-|"},
		"open_mouth":       {":o", ":-o", ":O", ":-O"},
		"rage":             {":@", ":-@"},
		"smile":            {":D", ":-D"},
		"smiley":           {":)", ":-)"},
		"smiling_imp":      {"]:)", "]:-)"},
		"sob":              {":,'(", ":,'-(", ";(", ";-("},
		"stuck_out_tongue": {":P", ":-P"},
		"sunglasses":       {"8-)", "B-)"},
		"sweat":            {",:(", ",:-("},
		"sweat_smile":      {",:)", ",:-)"},
		"unamused":         {":s", ":-S", ":z", ":-Z", ":$", ":-$"},
		"wink":             {";)", ";-)"},
	} {
		for _, s := range list {
			emojiShortcuts[s] = name
		}
	}
	for s := range emojiShortcuts {
		shortcutList = append(shortcutList, s)
	}
	// longest first, like the reverse-sorted alternation of the original
	sort.Slice(shortcutList, func(i, j int) bool {
		if len(shortcutList[i]) != len(shortcutList[j]) {
			return len(shortcutList[i]) > len(shortcutList[j])
		}
		return shortcutList[i] > shortcutList[j]
	})
}

var shortcutList []string

// shortcutStarts holds the first bytes of all emoticons.
const shortcutStarts = ":<>]oO0xX;8B,"

func emojiUnicode(name string) (string, bool) {
	e, ok := emojiDefs.Get(name)
	if !ok || !e.IsUnicode() {
		return "", false
	}
	return string(e.Unicode), true
}

func isZPCcRune(r rune) bool {
	return unicode.Is(unicode.Z, r) || unicode.Is(unicode.P, r) || unicode.Is(unicode.Cc, r)
}

// emojiMatch is a :code:, sticker or emoticon found in text.
type emojiMatch struct {
	start, end int
	html       string // rendered replacement
}

// findEmoji scans one text token the way markdown-it-emoji does.
func (r *Renderer) findEmoji(s string) []emojiMatch {
	var out []emojiMatch
	for i := 0; i < len(s); {
		if s[i] == ':' {
			if j := strings.IndexByte(s[i+1:min(len(s), i+66)], ':'); j > 0 {
				name := s[i+1 : i+1+j]
				end := i + 2 + j
				if st, ok := r.stickers[name]; ok {
					out = append(out, emojiMatch{i, end, st.html()})
					i = end
					continue
				}
				if name == "br" {
					out = append(out, emojiMatch{i, end, "<br/>"})
					i = end
					continue
				}
				if u, ok := emojiUnicode(name); ok {
					out = append(out, emojiMatch{i, end, u})
					i = end
					continue
				}
			}
		}
		matched := ""
		if strings.IndexByte(shortcutStarts, s[i]) < 0 {
			i++
			continue
		}
		for _, sc := range shortcutList {
			if strings.HasPrefix(s[i:], sc) {
				matched = sc
				break
			}
		}
		if matched != "" {
			end := i + len(matched)
			okBefore := i == 0 || isZPCcRune(runeBefore(s, i))
			okAfter := end == len(s) || isZPCcRune(runeAt(s, end))
			if okBefore && okAfter {
				if u, ok := emojiUnicode(emojiShortcuts[matched]); ok {
					out = append(out, emojiMatch{i, end, u})
				}
			}
			i = end
			continue
		}
		i++
	}
	return out
}
