package markdown

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/yuin/goldmark/ast"
	east "github.com/yuin/goldmark/extension/ast"
	"github.com/yuin/goldmark/renderer"
	"github.com/yuin/goldmark/util"
)

// nodeRenderer overrides goldmark's HTML for the nodes whose output the
// site defines (and renders this package's own nodes).
type nodeRenderer struct{ r *Renderer }

func (nr nodeRenderer) RegisterFuncs(reg renderer.NodeRendererFuncRegisterer) {
	reg.Register(ast.KindHeading, nr.heading)
	reg.Register(ast.KindBlockquote, nr.blockquote)
	reg.Register(ast.KindFencedCodeBlock, nr.fencedCode)
	reg.Register(ast.KindCodeBlock, nr.codeBlock)
	reg.Register(ast.KindLink, nr.link)
	reg.Register(ast.KindAutoLink, nr.autoLink)
	reg.Register(ast.KindImage, nr.image)
	reg.Register(east.KindStrikethrough, nr.strike)
	reg.Register(KindAutoLinkify, nr.linkified)
	reg.Register(KindTrustedHTML, nr.trusted)
	reg.Register(KindContainer, nr.container)
}

func decode(b []byte) string {
	return string(util.ResolveEntityNames(util.ResolveNumericReferences(util.UnescapePunctuations(b))))
}

func (nr nodeRenderer) heading(w util.BufWriter, src []byte, node ast.Node, entering bool) (ast.WalkStatus, error) {
	level := min(node.(*ast.Heading).Level+1, 6)
	if entering {
		_, _ = fmt.Fprintf(w, "<h%d>", level)
	} else {
		_, _ = fmt.Fprintf(w, "</h%d>\n", level)
	}
	return ast.WalkContinue, nil
}

func attrString(n ast.Node, name string) (string, bool) {
	v, ok := n.AttributeString(name)
	if !ok {
		return "", false
	}
	s, _ := v.(string)
	return s, true
}

func (nr nodeRenderer) blockquote(w util.BufWriter, src []byte, node ast.Node, entering bool) (ast.WalkStatus, error) {
	typ, alert := attrString(node, attrAlert)
	expand, _ := attrString(node, attrExpand)
	switch {
	case !alert && entering:
		_, _ = w.WriteString("<blockquote>")
	case !alert:
		_, _ = w.WriteString("</blockquote>")
	case entering:
		title, _ := attrString(node, attrTitle)
		_, _ = w.WriteString(alertOpening(typ, expand, title))
	case expand != "":
		_, _ = w.WriteString("</details>")
	default:
		_, _ = w.WriteString("</div>")
	}
	return ast.WalkContinue, nil
}

func codeText(src []byte, n ast.Node) string {
	var b strings.Builder
	lines := n.Lines()
	for i := 0; i < lines.Len(); i++ {
		seg := lines.At(i)
		b.Write(seg.Value(src))
	}
	return b.String()
}

func (nr nodeRenderer) fencedCode(w util.BufWriter, src []byte, node ast.Node, entering bool) (ast.WalkStatus, error) {
	if !entering {
		return ast.WalkContinue, nil
	}
	n := node.(*ast.FencedCodeBlock)
	code := codeText(src, n)
	lang := ""
	if n.Info != nil {
		if f := strings.Fields(decode(n.Info.Segment.Value(src))); len(f) > 0 {
			lang = f[0]
		}
	}
	if lang == "" {
		_, _ = w.WriteString("<pre><code>" + escapeHTML(code) + "</code></pre>\n")
		return ast.WalkContinue, nil
	}
	body, ok := highlight(code, lang)
	if !ok {
		body = escapeHTML(code)
	}
	_, _ = w.WriteString(`<pre><code class="language-` + escapeHTML(lang) + `">` + body + "</code></pre>\n")
	return ast.WalkContinue, nil
}

func (nr nodeRenderer) codeBlock(w util.BufWriter, src []byte, node ast.Node, entering bool) (ast.WalkStatus, error) {
	if entering {
		_, _ = w.WriteString("<pre><code>" + escapeHTML(codeText(src, node)) + "</code></pre>\n")
	}
	return ast.WalkContinue, nil
}

// anchor writes <a …> for a normalised href, applying the site's link
// rewriting (internal → relative, nsapp → data-href, others → /jump).
func (nr nodeRenderer) anchor(w util.BufWriter, href, title string) error {
	h, extra, err := nr.r.rewrite(href)
	if err != nil {
		return err
	}
	_, _ = w.WriteString(`<a href="` + escapeHTML(h) + `"`)
	if title != "" {
		_, _ = w.WriteString(` title="` + escapeHTML(title) + `"`)
	}
	_, _ = w.WriteString(extra + ">")
	return nil
}

func (nr nodeRenderer) link(w util.BufWriter, src []byte, node ast.Node, entering bool) (ast.WalkStatus, error) {
	n := node.(*ast.Link)
	raw := decode(n.Destination)
	dest := normalizeLink(raw)
	title := ""
	if n.Title != nil {
		title = decode(n.Title)
	}
	if !urlAllowed(dest) {
		// markdown-it does not create the link: the source stays text
		if entering {
			_, _ = w.WriteString("[")
		} else {
			_, _ = w.WriteString("](" + escapeHTML(raw) + titleSuffix(title) + ")")
		}
		return ast.WalkContinue, nil
	}
	if !entering {
		_, _ = w.WriteString("</a>")
		return ast.WalkContinue, nil
	}
	if err := nr.anchor(w, dest, title); err != nil {
		return ast.WalkStop, err
	}
	return ast.WalkContinue, nil
}

func titleSuffix(title string) string {
	if title == "" {
		return ""
	}
	return ` "` + escapeHTML(title) + `"`
}

func (nr nodeRenderer) autoLink(w util.BufWriter, src []byte, node ast.Node, entering bool) (ast.WalkStatus, error) {
	if !entering {
		return ast.WalkContinue, nil
	}
	n := node.(*ast.AutoLink)
	label := string(n.Label(src))
	url := string(n.URL(src))
	if n.AutoLinkType == ast.AutoLinkEmail && !strings.HasPrefix(strings.ToLower(url), "mailto:") {
		url = "mailto:" + url
	}
	dest := normalizeLink(url)
	if !urlAllowed(dest) {
		_, _ = w.WriteString("&lt;" + escapeHTML(label) + "&gt;")
		return ast.WalkSkipChildren, nil
	}
	if err := nr.anchor(w, dest, ""); err != nil {
		return ast.WalkStop, err
	}
	_, _ = w.WriteString(escapeHTML(normalizeLinkText(label)) + "</a>")
	return ast.WalkSkipChildren, nil
}

func (nr nodeRenderer) linkified(w util.BufWriter, src []byte, node ast.Node, entering bool) (ast.WalkStatus, error) {
	if !entering {
		return ast.WalkContinue, nil
	}
	n := node.(*linkifyNode)
	if err := nr.anchor(w, normalizeLink(n.url), ""); err != nil {
		return ast.WalkStop, err
	}
	_, _ = w.WriteString(escapeHTML(n.text) + "</a>")
	return ast.WalkContinue, nil
}

var reBilibili = regexp.MustCompile(`^https?://(www|m)\.bilibili.com/video/(BV\w+)/?`)

func (nr nodeRenderer) image(w util.BufWriter, src []byte, node ast.Node, entering bool) (ast.WalkStatus, error) {
	n := node.(*ast.Image)
	raw := decode(n.Destination)
	dest := normalizeLink(raw)
	title := ""
	if n.Title != nil {
		title = decode(n.Title)
	}
	if !urlAllowed(dest) {
		if entering {
			_, _ = w.WriteString("![")
		} else {
			_, _ = w.WriteString("](" + escapeHTML(raw) + titleSuffix(title) + ")")
		}
		return ast.WalkContinue, nil
	}
	if !entering {
		return ast.WalkContinue, nil
	}
	if m := reBilibili.FindStringSubmatch(dest); m != nil {
		_, _ = w.WriteString(`<iframe src="//player.bilibili.com/player.html?autoplay=0&high_quality=1&bvid=` + m[2] +
			`&page=1" scrolling="no" border="0" frameborder="no" framespacing="0" allowfullscreen="true"  style="width:100%" onload="resizeIframe(this)"> </iframe>` + "\n")
		return ast.WalkSkipChildren, nil
	}
	_, _ = w.WriteString(`<img src="` + escapeHTML(dest) + `" alt="` + escapeHTML(altText(src, n)) + `"`)
	if title != "" {
		_, _ = w.WriteString(` title="` + escapeHTML(title) + `"`)
	}
	_, _ = w.WriteString(">")
	return ast.WalkSkipChildren, nil
}

// altText is markdown-it's renderInlineAsText: text and nested image alts.
func altText(src []byte, n ast.Node) string {
	var b strings.Builder
	for c := n.FirstChild(); c != nil; c = c.NextSibling() {
		switch t := c.(type) {
		case *ast.Text:
			b.WriteString(decode(t.Segment.Value(src)))
			if t.SoftLineBreak() || t.HardLineBreak() {
				b.WriteByte('\n')
			}
		case *ast.String:
			b.Write(t.Value)
		case *ast.CodeSpan:
		default:
			b.WriteString(altText(src, c))
		}
	}
	return b.String()
}

func (nr nodeRenderer) strike(w util.BufWriter, src []byte, node ast.Node, entering bool) (ast.WalkStatus, error) {
	if entering {
		_, _ = w.WriteString("<s>")
	} else {
		_, _ = w.WriteString("</s>")
	}
	return ast.WalkContinue, nil
}

func (nr nodeRenderer) trusted(w util.BufWriter, src []byte, node ast.Node, entering bool) (ast.WalkStatus, error) {
	if entering {
		_, _ = w.WriteString(node.(*trustedHTML).html)
	}
	return ast.WalkContinue, nil
}

func (nr nodeRenderer) container(w util.BufWriter, src []byte, node ast.Node, entering bool) (ast.WalkStatus, error) {
	n := node.(*containerNode)
	var s string
	switch {
	case n.kind == containerDetails && entering:
		s = "<details><summary>" + escapeHTML(n.title) + "</summary>\n"
	case n.kind == containerDetails:
		s = "</details>\n"
	case n.kind == containerTabs && entering:
		s = `<div class="nsk-magic-tabs">`
	case n.kind == containerTabs:
		s = "</div>\n"
	case entering:
		s = `<div class="nsk-magic-tab-title">` + escapeHTML(n.title) + "</div>\n" + `<div class="nsk-magic-tab-body">`
	default:
		s = "</div>"
	}
	_, _ = w.WriteString(s)
	return ast.WalkContinue, nil
}

// rewrite is the site's link_open rule.
func (r *Renderer) rewrite(h string) (href, extra string, err error) {
	u, err := parseURL(h)
	if err != nil {
		return "", "", fmt.Errorf("渲染出错: TypeError: %w", err)
	}
	if u.scheme == "nsapp" {
		return "javascript://void(0)", ` data-href="` + escapeHTML(h) + `"`, nil
	}
	if r.hosts[u.host] {
		// absolute links to this site become relative; a rest starting
		// with // would be protocol-relative to another host, so keep those
		if u.rest >= 0 && !strings.HasPrefix(h[u.rest:], "//") {
			return h[u.rest:], "", nil
		}
		return h, "", nil
	}
	return "/jump?to=" + encodeURIComponent(h), ` target="_blank"`, nil
}
