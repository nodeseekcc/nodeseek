// Package markdown renders post/comment markdown exactly like the original
// site. The original pipeline is markdown-it 13.0.1 plus a set of custom
// plugins (stickers, mentions, link rewriting, callouts, tabs, highlight.js…).
// Instead of re-implementing those quirks in Go, the very same JavaScript is
// executed inside an embedded goja runtime, which guarantees byte-identical
// output with the editor preview.
package markdown

import (
	"embed"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"sync"

	"github.com/dop251/goja"
)

// js/nsk_markdown.js is generated from the frontend assets by
// scripts/extract-markdown.sh and is not in the repository.
//
//go:embed js
var jsFiles embed.FS

// ErrNoPlugins means js/nsk_markdown.js was not generated before the build.
var ErrNoPlugins = errors.New("internal/markdown/js/nsk_markdown.js is missing: supply the frontend assets and run `make frontend`")

var (
	compileOnce sync.Once
	progMD      *goja.Program
	progNSK     *goja.Program
	compileErr  error
)

func compile() {
	compileOnce.Do(func() {
		markdownItSrc, err := jsFiles.ReadFile("js/markdown-it-13.0.1.min.js")
		if err != nil {
			compileErr = err
			return
		}
		nskSrc, err := jsFiles.ReadFile("js/nsk_markdown.js")
		if err != nil {
			compileErr = ErrNoPlugins
			return
		}
		progMD, compileErr = goja.Compile("markdown-it.min.js", string(markdownItSrc), false)
		if compileErr != nil {
			return
		}
		// nsk_markdown.js is written as a CommonJS module; strip the require.
		src := strings.Replace(string(nskSrc), "const markdownit = require('./markdown-it-13.0.1.min.js');", "const markdownit = globalThis.markdownit;", 1)
		progNSK, compileErr = goja.Compile("nsk_markdown.js", src, false)
	})
}

// Renderer is a pool of JS runtimes. goja runtimes are not goroutine safe,
// so each render borrows one.
type Renderer struct {
	hosts []string
	pool  chan *instance
	size  int
	mu    sync.Mutex
	made  int
}

type instance struct {
	vm     *goja.Runtime
	render goja.Callable
	md     goja.Value
}

// New creates a renderer. internalHosts are hosts whose absolute links are
// made relative (no /jump redirect). The original list is always included so
// @mentions (normalised to https://www.nodeseek.com/member?t=) stay relative.
func New(internalHosts []string, poolSize int) (*Renderer, error) {
	compile()
	if compileErr != nil {
		return nil, compileErr
	}
	if poolSize <= 0 {
		poolSize = 4
	}
	hosts := []string{"127.0.0.1:3000", "www.nodeseek.com", "dev.nodeseek.com", "alpha.nodeseek.com"}
	for _, h := range internalHosts {
		h = strings.TrimSpace(strings.ToLower(h))
		if h != "" && !contains(hosts, h) {
			hosts = append(hosts, h)
		}
	}
	r := &Renderer{hosts: hosts, pool: make(chan *instance, poolSize), size: poolSize}
	// warm up one instance so configuration errors surface at startup
	inst, err := r.newInstance()
	if err != nil {
		return nil, err
	}
	r.made = 1
	r.pool <- inst
	return r, nil
}

func contains(s []string, v string) bool {
	for _, x := range s {
		if x == v {
			return true
		}
	}
	return false
}

func (r *Renderer) newInstance() (*instance, error) {
	vm := goja.New()
	vm.SetFieldNameMapper(goja.TagFieldNameMapper("json", true))
	if err := installURL(vm); err != nil {
		return nil, err
	}
	if _, err := vm.RunProgram(progMD); err != nil {
		return nil, fmt.Errorf("load markdown-it: %w", err)
	}
	if _, ok := goja.AssertFunction(vm.Get("markdownit")); !ok {
		return nil, errors.New("markdown-it did not register globalThis.markdownit")
	}
	module := vm.NewObject()
	_ = module.Set("exports", vm.NewObject())
	_ = vm.Set("module", module)
	if _, err := vm.RunProgram(progNSK); err != nil {
		return nil, fmt.Errorf("load nsk_markdown: %w", err)
	}
	// Re-implement createRenderer with a configurable host list (identical
	// plugin order to the editor's setup()).
	hostsJS := "["
	for i, h := range r.hosts {
		if i > 0 {
			hostsJS += ","
		}
		hostsJS += fmt.Sprintf("%q", h)
	}
	hostsJS += "]"
	v, err := vm.RunString("module.exports.createRenderer(" + hostsJS + ")")
	if err != nil {
		return nil, err
	}
	mdObj := v.ToObject(vm)
	renderFn, ok := goja.AssertFunction(mdObj.Get("render"))
	if !ok {
		return nil, errors.New("renderer has no render()")
	}
	return &instance{vm: vm, md: v, render: renderFn}, nil
}

func (r *Renderer) get() (*instance, error) {
	select {
	case inst := <-r.pool:
		return inst, nil
	default:
	}
	r.mu.Lock()
	if r.made < r.size {
		r.made++
		r.mu.Unlock()
		inst, err := r.newInstance()
		if err != nil {
			r.mu.Lock()
			r.made--
			r.mu.Unlock()
			return nil, err
		}
		return inst, nil
	}
	r.mu.Unlock()
	return <-r.pool, nil
}

// Render converts markdown to HTML. An error is returned when the original
// renderer would throw (e.g. `[x](https://)` → "Invalid URL").
func (r *Renderer) Render(src string) (html string, err error) {
	inst, err := r.get()
	if err != nil {
		return "", err
	}
	defer func() {
		if rec := recover(); rec != nil {
			err = fmt.Errorf("render panic: %v", rec)
		}
		r.pool <- inst
	}()
	v, err := inst.render(inst.md, inst.vm.ToValue(src))
	if err != nil {
		var ex *goja.Exception
		if errors.As(err, &ex) {
			return "", fmt.Errorf("渲染出错: %s", ex.Value().String())
		}
		return "", err
	}
	return v.String(), nil
}

// MustRender renders and falls back to escaped text on error.
func (r *Renderer) MustRender(src string) string {
	h, err := r.Render(src)
	if err != nil {
		return "<p>" + escapeHTML(src) + "</p>\n"
	}
	return h
}

func escapeHTML(s string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;").Replace(s)
}

// installURL provides a minimal WHATWG URL implementation sufficient for the
// link-rewrite plugin: new URL(href, base) with protocol/host/origin.
func installURL(vm *goja.Runtime) error {
	parse := func(call goja.FunctionCall) goja.Value {
		href := call.Argument(0).String()
		base := ""
		if len(call.Arguments) > 1 && !goja.IsUndefined(call.Argument(1)) {
			base = call.Argument(1).String()
		}
		res, err := whatwgParse(href, base)
		if err != nil {
			panic(vm.NewTypeError("Invalid URL"))
		}
		o := vm.NewObject()
		for k, v := range res {
			_ = o.Set(k, v)
		}
		return o
	}
	if err := vm.Set("__nskParseURL", parse); err != nil {
		return err
	}
	_, err := vm.RunString(`
	globalThis.URL = function URL(h, b) {
		var r = __nskParseURL(String(h), b === undefined ? undefined : String(b));
		for (var k in r) this[k] = r[k];
	};
	URL.prototype.toString = function(){ return this.href; };
	`)
	return err
}

var specialPorts = map[string]string{"http": "80", "https": "443", "ws": "80", "wss": "443", "ftp": "21"}

func whatwgParse(href, base string) (map[string]string, error) {
	h := strings.TrimSpace(href)
	u, err := url.Parse(h)
	if err != nil {
		return nil, err
	}
	if u.Scheme == "" {
		if base == "" {
			return nil, errors.New("relative URL without base")
		}
		b, err := url.Parse(base)
		if err != nil {
			return nil, err
		}
		u = b.ResolveReference(u)
	}
	scheme := strings.ToLower(u.Scheme)
	_, special := specialPorts[scheme]
	host := strings.ToLower(u.Host)
	if special && u.Hostname() == "" {
		return nil, errors.New("empty host")
	}
	if special {
		if p := u.Port(); p != "" && p == specialPorts[scheme] {
			host = strings.ToLower(u.Hostname())
		}
	}
	origin := "null"
	if special && scheme != "ftp" || scheme == "ftp" {
		origin = scheme + "://" + host
	}
	if !special {
		origin = "null"
	}
	path := u.EscapedPath()
	if special && path == "" {
		path = "/"
	}
	search := ""
	if u.RawQuery != "" || u.ForceQuery {
		search = "?" + u.RawQuery
	}
	hash := ""
	if u.Fragment != "" {
		hash = "#" + u.EscapedFragment()
	}
	full := scheme + ":"
	if u.Opaque != "" {
		full += u.Opaque
	} else {
		if special || u.Host != "" {
			full += "//" + host
		}
		full += path
	}
	full += search + hash
	return map[string]string{
		"protocol": scheme + ":",
		"host":     host,
		"hostname": strings.ToLower(u.Hostname()),
		"port":     u.Port(),
		"origin":   origin,
		"pathname": path,
		"search":   search,
		"hash":     hash,
		"href":     full,
	}, nil
}
