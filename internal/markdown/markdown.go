// Package markdown renders post and comment markdown to HTML.
//
// It follows the dialect of the original site (markdown-it with
// breaks/linkify and a set of plugins), implemented on goldmark:
//
//   - single newlines become <br>, raw HTML is shown as text;
//   - headings are shifted down one level (# → h2, capped at h6);
//   - GFM tables, ~~strikethrough~~ (rendered as <s>), emoji shortcodes
//     (:smile:) and emoticons, and stickers (:xhj020:) from files on disk;
//   - bare URLs and @mentions are linked; links to the site's own hosts are
//     made relative, nsapp:// links keep their target in data-href and all
//     other links go through /jump?to=…;
//   - GitHub alerts (> [!NOTE]), ::: details / tabs / tab-item containers;
//   - fenced code is highlighted with highlight.js class names.
//
// Only http, https, mailto, nsapp and relative URLs are ever emitted in
// href/src; links with any other scheme are left as text.
package markdown

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"strings"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/renderer"
	"github.com/yuin/goldmark/renderer/html"
	"github.com/yuin/goldmark/util"
)

// defaultHosts are always treated as the site itself (mentions are
// normalised to https://www.nodeseek.com/member?t=… and must stay relative).
var defaultHosts = []string{"127.0.0.1:3000", "www.nodeseek.com", "dev.nodeseek.com", "alpha.nodeseek.com"}

// Renderer converts markdown to HTML. It is safe for concurrent use.
type Renderer struct {
	md       goldmark.Markdown
	hosts    map[string]bool
	stickers map[string]sticker
}

type options struct {
	stickerDir string
	stickerSet bool
}

// Option configures New.
type Option func(*options)

// WithStickerDir sets the directory holding the sticker groups
// (<dir>/ac/01.png, <dir>/emoji/05.webm, …). It defaults to
// $PUBLIC_DIR/static/image/sticker (PUBLIC_DIR defaults to web/public).
// An empty or missing directory disables stickers: codes stay literal.
func WithStickerDir(dir string) Option {
	return func(o *options) { o.stickerDir, o.stickerSet = dir, true }
}

// DefaultStickerDir is the sticker directory used without WithStickerDir.
func DefaultStickerDir() string {
	pub := os.Getenv("PUBLIC_DIR")
	if pub == "" {
		pub = "web/public"
	}
	return filepath.Join(pub, "static", "image", "sticker")
}

// New creates a renderer. internalHosts are hosts whose absolute links are
// made relative (no /jump redirect), in addition to the original site's
// hosts. poolSize is accepted for compatibility and ignored.
func New(internalHosts []string, poolSize int, opts ...Option) (*Renderer, error) {
	_ = poolSize
	var o options
	for _, opt := range opts {
		opt(&o)
	}
	if !o.stickerSet {
		o.stickerDir = DefaultStickerDir()
	}
	r := &Renderer{hosts: map[string]bool{}, stickers: loadStickers(o.stickerDir)}
	for _, h := range append(append([]string{}, defaultHosts...), internalHosts...) {
		if h = strings.TrimSpace(strings.ToLower(h)); h != "" {
			r.hosts[h] = true
		}
	}
	r.md = goldmark.New(
		goldmark.WithParser(newParser(r)),
		goldmark.WithRendererOptions(html.WithHardWraps()),
		goldmark.WithExtensions(extension.NewTable(extension.WithTableCellAlignMethod(extension.TableCellAlignStyle))),
	)
	r.md.Renderer().AddOptions(renderer.WithNodeRenderers(util.Prioritized(nodeRenderer{r}, 100)))
	return r, nil
}

// newParser is goldmark's CommonMark parser without raw HTML (markdown-it
// is used with html:false, so tags are plain text), plus the site's syntax.
func newParser(r *Renderer) parser.Parser {
	blocks := filterOut(parser.DefaultBlockParsers(), parser.NewHTMLBlockParser())
	blocks = append(blocks, util.Prioritized(containerParser{}, 750))
	inlines := filterOut(parser.DefaultInlineParsers(), parser.NewRawHTMLParser())
	inlines = append(inlines, util.Prioritized(strikeParser{}, 500))
	return parser.NewParser(
		parser.WithBlockParsers(blocks...),
		parser.WithInlineParsers(inlines...),
		parser.WithParagraphTransformers(append(parser.DefaultParagraphTransformers(), util.Prioritized(alertTransformer{}, 200))...),
		parser.WithASTTransformers(util.Prioritized(textTransformer{r}, 100)),
	)
}

// filterOut drops the parsers of the same type as like.
func filterOut(list []util.PrioritizedValue, like any) []util.PrioritizedValue {
	var out []util.PrioritizedValue
	for _, v := range list {
		if reflect.TypeOf(v.Value) == reflect.TypeOf(like) {
			continue
		}
		out = append(out, v)
	}
	return out
}

// Render converts markdown to HTML. An error is returned for links a
// browser could not parse (e.g. `[x](https://)` → "Invalid URL").
func (r *Renderer) Render(src string) (string, error) {
	var buf bytes.Buffer
	if err := r.md.Convert([]byte(src), &buf); err != nil {
		return "", err
	}
	return buf.String(), nil
}

// MustRender renders and falls back to escaped text on error.
func (r *Renderer) MustRender(src string) string {
	h, err := r.Render(src)
	if err != nil {
		return "<p>" + escapeHTML(src) + "</p>\n"
	}
	return h
}

var htmlEscaper = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;")

func escapeHTML(s string) string { return htmlEscaper.Replace(s) }
