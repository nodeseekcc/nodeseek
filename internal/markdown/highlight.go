package markdown

import (
	"strconv"
	"strings"

	"github.com/alecthomas/chroma/v2"
	"github.com/alecthomas/chroma/v2/lexers"
)

// maxHighlight bounds the size of code blocks that get syntax highlighting.
const maxHighlight = 128 << 10

// hljsEscape escapes like highlight.js (which also escapes ').
var hljsEscape = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;", "'", "&#x27;")

// hljsClass maps a chroma token type to the highlight.js class that the
// site's stylesheets already style; "" means no span.
func hljsClass(t chroma.TokenType) string {
	switch t {
	case chroma.KeywordConstant:
		return "hljs-literal"
	case chroma.KeywordType:
		return "hljs-type"
	case chroma.NameBuiltin, chroma.NameBuiltinPseudo:
		return "hljs-built_in"
	case chroma.NameFunction, chroma.NameFunctionMagic, chroma.NameClass, chroma.NameException:
		return "hljs-title"
	case chroma.NameTag:
		return "hljs-name"
	case chroma.NameAttribute:
		return "hljs-attr"
	case chroma.NameDecorator, chroma.CommentPreproc, chroma.CommentPreprocFile, chroma.CommentHashbang, chroma.GenericPrompt:
		return "hljs-meta"
	case chroma.NameVariable, chroma.NameVariableClass, chroma.NameVariableGlobal, chroma.NameVariableInstance, chroma.NameVariableMagic:
		return "hljs-variable"
	case chroma.NameLabel, chroma.NameEntity, chroma.LiteralStringSymbol:
		return "hljs-symbol"
	case chroma.NameConstant:
		return "hljs-literal"
	case chroma.LiteralStringRegex:
		return "hljs-regexp"
	case chroma.LiteralStringInterpol:
		return "hljs-subst"
	case chroma.OperatorWord:
		return "hljs-keyword"
	case chroma.GenericHeading, chroma.GenericSubheading:
		return "hljs-section"
	case chroma.GenericDeleted:
		return "hljs-deletion"
	case chroma.GenericInserted:
		return "hljs-addition"
	case chroma.GenericEmph:
		return "hljs-emphasis"
	case chroma.GenericStrong:
		return "hljs-strong"
	}
	switch {
	case t.InCategory(chroma.Keyword):
		return "hljs-keyword"
	case t.InSubCategory(chroma.LiteralString):
		return "hljs-string"
	case t.InSubCategory(chroma.LiteralNumber), t == chroma.LiteralDate:
		return "hljs-number"
	case t.InCategory(chroma.Comment):
		return "hljs-comment"
	}
	return ""
}

// highlight returns highlight.js-style HTML for code, or ok=false when the
// language is unknown (the caller then just escapes the code).
func highlight(code, lang string) (string, bool) {
	if lang == "" || len(code) > maxHighlight {
		return "", false
	}
	if strings.EqualFold(lang, "ansi") {
		return ansiEscape(escapeHTML(code)), true
	}
	lexer := lexers.Get(lang)
	if lexer == nil {
		return "", false
	}
	it, err := lexer.Tokenise(nil, code)
	if err != nil {
		return "", false
	}
	var b strings.Builder
	remaining := len(code) // chroma may append a final newline
	cur, buf := "", strings.Builder{}
	flush := func() {
		if buf.Len() == 0 {
			return
		}
		if cur != "" {
			// trailing whitespace (e.g. the newline ending a comment) stays outside
			v := buf.String()
			t := strings.TrimRight(v, " \t\r\n")
			if t != "" {
				b.WriteString(`<span class="` + cur + `">` + hljsEscape.Replace(t) + `</span>`)
			}
			b.WriteString(v[len(t):])
		} else {
			b.WriteString(hljsEscape.Replace(buf.String()))
		}
		buf.Reset()
	}
	for tok := it(); tok != chroma.EOF; tok = it() {
		v := tok.Value
		if len(v) > remaining {
			v = v[:remaining]
		}
		remaining -= len(v)
		if v == "" {
			continue
		}
		cls := hljsClass(tok.Type)
		if strings.TrimSpace(v) == "" {
			// whitespace joins the current span rather than splitting it
			buf.WriteString(v)
			continue
		}
		if cls != cur {
			flush()
			cur = cls
		}
		buf.WriteString(v)
	}
	flush()
	return b.String(), true
}

// ansiEscape shows control characters of `ansi` blocks as empty spans the
// front end can style, like the original renderer.
func ansiEscape(s string) string {
	var b strings.Builder
	for _, r := range s {
		if (r < 0x20 || r == 0x7f) && r != '\n' && r != '\r' && r != '\t' {
			b.WriteString(`<span data-ansicode="` + strconv.Itoa(int(r)) + `"></span>`)
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}
