package markdown

import (
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
)

// KindAutoLinkify is a link found in plain text (URL or @mention).
var KindAutoLinkify = ast.NewNodeKind("NSLinkify")

type linkifyNode struct {
	ast.BaseInline
	url  string // href before normalisation
	text string // shown text
}

func (n *linkifyNode) Kind() ast.NodeKind { return KindAutoLinkify }
func (n *linkifyNode) Dump(source []byte, level int) {
	ast.DumpHelper(n, source, level, map[string]string{"url": n.url}, nil)
}

// KindTrustedHTML is markup produced by this package (emoji, stickers).
var KindTrustedHTML = ast.NewNodeKind("NSTrustedHTML")

type trustedHTML struct {
	ast.BaseInline
	html string
}

func (n *trustedHTML) Kind() ast.NodeKind { return KindTrustedHTML }
func (n *trustedHTML) Dump(source []byte, level int) {
	ast.DumpHelper(n, source, level, map[string]string{"html": n.html}, nil)
}

// textTransformer runs over the text of every inline container, like
// markdown-it's core rules: linkify (outside links), then emoji/stickers
// (outside autolinks).
type textTransformer struct{ r *Renderer }

func (t textTransformer) Transform(doc *ast.Document, reader text.Reader, pc parser.Context) {
	t.walk(doc, reader.Source(), false)
}

func (t textTransformer) walk(n ast.Node, src []byte, inLink bool) {
	for c := n.FirstChild(); c != nil; {
		switch c.Kind() {
		case ast.KindText:
			last := c
			for !breaksRun(last) {
				nx, ok := last.NextSibling().(*ast.Text)
				if !ok || nx.IsRaw() || nx.Segment.Start != last.(*ast.Text).Segment.Stop {
					break
				}
				last = nx
			}
			next := last.NextSibling()
			if !c.(*ast.Text).IsRaw() {
				t.processRun(n, c.(*ast.Text), last.(*ast.Text), src, inLink)
			}
			c = next
			continue
		case ast.KindCodeSpan, ast.KindImage, ast.KindAutoLink, ast.KindRawHTML, KindAutoLinkify, KindTrustedHTML:
		case ast.KindLink:
			t.walk(c, src, true)
		default:
			if c.HasChildren() {
				t.walk(c, src, inLink)
			}
		}
		c = c.NextSibling()
	}
}

func breaksRun(n ast.Node) bool {
	tx := n.(*ast.Text)
	return tx.SoftLineBreak() || tx.HardLineBreak() || tx.IsRaw()
}

type piece struct {
	start, stop int // offsets into src for text pieces
	node        ast.Node
}

func (t textTransformer) processRun(parent ast.Node, first, last *ast.Text, src []byte, inLink bool) {
	base := first.Segment.Start
	raw := string(src[base:last.Segment.Stop])
	var pieces []piece
	changed := false
	addText := func(a, b int) {
		if a >= b {
			return
		}
		if k := len(pieces) - 1; k >= 0 && pieces[k].node == nil && pieces[k].stop == base+a {
			pieces[k].stop = base + b
			return
		}
		pieces = append(pieces, piece{start: base + a, stop: base + b})
	}
	emoji := func(a, b int) {
		pos := a
		for _, m := range t.r.findEmoji(raw[a:b]) {
			addText(pos, a+m.start)
			pieces = append(pieces, piece{node: &trustedHTML{html: m.html}})
			pos = a + m.end
			changed = true
		}
		addText(pos, b)
	}
	plain := func(a, b int) {
		if inLink {
			emoji(a, b)
			return
		}
		pos := a
		for _, m := range linkify(raw[a:b]) {
			emoji(pos, a+m.start)
			ln := &linkifyNode{url: m.url}
			switch m.schema {
			case "":
				ln.text = normalizeLinkText("http://" + m.text)[len("http://"):]
			case "@":
				ln.text = m.text
			default:
				ln.text = normalizeLinkText(m.text)
			}
			pieces = append(pieces, piece{node: ln})
			pos = a + m.end
			changed = true
		}
		emoji(pos, b)
	}
	// Backslash escapes and entities are separate tokens in markdown-it, so
	// matches never span them.
	start := 0
	for i := 0; i < len(raw); {
		n := specialLen(raw, i)
		if n == 0 {
			i++
			continue
		}
		plain(start, i)
		addText(i, i+n)
		i += n
		start = i
	}
	plain(start, len(raw))
	if !changed {
		return
	}
	soft, hard := last.SoftLineBreak(), last.HardLineBreak()
	var lastNew ast.Node
	for _, p := range pieces {
		node := p.node
		if node == nil {
			node = ast.NewTextSegment(text.NewSegment(p.start, p.stop))
		}
		parent.InsertBefore(parent, first, node)
		lastNew = node
	}
	for c := ast.Node(first); ; {
		nx := c.NextSibling()
		parent.RemoveChild(parent, c)
		if c == ast.Node(last) {
			break
		}
		c = nx
	}
	if soft || hard {
		tx, ok := lastNew.(*ast.Text)
		if !ok {
			tx = ast.NewTextSegment(text.NewSegment(last.Segment.Stop, last.Segment.Stop))
			parent.InsertAfter(parent, lastNew, tx)
		}
		tx.SetSoftLineBreak(soft)
		tx.SetHardLineBreak(hard)
	}
}

// specialLen returns the length of a backslash escape or entity at s[i].
func specialLen(s string, i int) int {
	switch s[i] {
	case '\\':
		if i+1 < len(s) && util.IsPunct(s[i+1]) {
			return 2
		}
	case '&':
		j := i + 1
		if j < len(s) && s[j] == '#' {
			j++
			hex := j < len(s) && (s[j] == 'x' || s[j] == 'X')
			if hex {
				j++
			}
			k := j
			for k < len(s) && k-j < 8 && (hex && isHex(s[k]) || !hex && s[k] >= '0' && s[k] <= '9') {
				k++
			}
			if k > j && k < len(s) && s[k] == ';' && (hex && k-j <= 6 || !hex && k-j <= 7) {
				return k + 1 - i
			}
			return 0
		}
		k := j
		for k < len(s) && k-j < 32 && isAlnum(s[k]) {
			k++
		}
		if k > j && k < len(s) && s[k] == ';' {
			if _, ok := util.LookUpHTML5EntityByName(s[j:k]); ok {
				return k + 1 - i
			}
		}
	}
	return 0
}
