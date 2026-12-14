package app

import (
	"net/http"
	"net/url"
	"strings"
)

// jumpAllowed lists sites that /jump forwards to without the warning page.
// A host matches when its last two labels equal an entry.
var jumpAllowed = map[string]bool{
	"github.com": true, "gitlab.com": true, "docker.com": true, "mozilla.org": true,
	"stackoverflow.com": true, "t.me": true, "bilibili.com": true, "youtube.com": true,
	"twitter.com": true, "x.com": true, "facebook.com": true, "wikipedia.org": true,
	"google.com": true, "nodeseek.com": true,
}

type jumpView struct {
	URL   string
	Host  string
	Valid bool
}

// pageJump is the "you are leaving this site" page that markdown links to.
func (a *App) pageJump(w http.ResponseWriter, r *http.Request) {
	v := &jumpView{URL: r.URL.Query().Get("to")}
	if u, err := url.Parse(v.URL); err == nil && u.Host != "" && (u.Scheme == "http" || u.Scheme == "https") {
		stripAffiliate(u)
		v.URL, v.Host, v.Valid = u.String(), u.Hostname(), true
		if jumpAllowed[registrable(u.Hostname())] {
			w.Header().Set("Referrer-Policy", "no-referrer")
			http.Redirect(w, r, v.URL, http.StatusFound)
			return
		}
	} else if err == nil && u.Scheme == "mailto" && u.Opaque != "" {
		v.Host, v.Valid = u.Opaque, true
	}
	p := a.newPage(r, "jump", "即将离开本站")
	p.NoIndex = true
	p.Data = v
	w.Header().Set("Referrer-Policy", "no-referrer")
	a.render(w, r, "jump", p, 0)
}

func registrable(host string) string {
	parts := strings.Split(strings.ToLower(strings.TrimSuffix(host, ".")), ".")
	if len(parts) < 2 {
		return host
	}
	return parts[len(parts)-2] + "." + parts[len(parts)-1]
}

// stripAffiliate drops referral parameters that the original site removed.
func stripAffiliate(u *url.URL) {
	if h := u.Hostname(); h == "dmit.io" || strings.HasSuffix(h, ".dmit.io") {
		q := u.Query()
		if q.Has("aff") {
			q.Del("aff")
			u.RawQuery = q.Encode()
		}
	}
}

// serviceWorker replaces the service worker of the previous frontend: it
// clears that worker's caches and unregisters itself, so returning visitors
// stop getting cached pages of the old UI.
func (a *App) serviceWorker(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Write([]byte(`self.addEventListener('install', () => self.skipWaiting())
self.addEventListener('activate', (event) => {
  event.waitUntil((async () => {
    for (const key of await caches.keys()) await caches.delete(key)
    await self.registration.unregister()
    for (const client of await self.clients.matchAll({ type: 'window' })) client.navigate(client.url)
  })())
})
`))
}
