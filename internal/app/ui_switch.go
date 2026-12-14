package app

import (
	"net/http"
	"net/url"
	"strings"
)

// uiCookie picks the interface when the rewritten frontend (branch main) and
// the classic one (branch classic) run side by side: the reverse proxy sends
// requests carrying ui=classic to the classic container, everything else to
// the rewritten one (see deploy/Caddyfile). Without that proxy rule the cookie
// does nothing, so the switch is shown only when UI_SWITCH is set.
const uiCookie = "ui"

// switchUI handles /switch-ui?to=classic|new[&next=/path]: it sets or clears
// the cookie and goes back to the page the user came from.
func (a *App) switchUI(w http.ResponseWriter, r *http.Request) {
	c := &http.Cookie{Name: uiCookie, Path: "/", HttpOnly: true, Secure: a.cfg.CookieSecure, SameSite: http.SameSiteLaxMode}
	switch r.URL.Query().Get("to") {
	case "classic":
		c.Value, c.MaxAge = "classic", 400*24*3600
	case "new":
		c.MaxAge = -1
	default:
		http.Error(w, "to must be classic or new", http.StatusBadRequest)
		return
	}
	http.SetCookie(w, c)
	w.Header().Set("Cache-Control", "no-store")
	http.Redirect(w, r, switchTarget(r), http.StatusSeeOther)
}

// switchTarget is ?next= or the Referer when either is a page of this site,
// and the home page otherwise.
func switchTarget(r *http.Request) string {
	if p := r.URL.Query().Get("next"); localPath(p) {
		return p
	}
	if u, err := url.Parse(r.Referer()); err == nil && u.Host == r.Host {
		if p := u.RequestURI(); localPath(p) {
			return p
		}
	}
	return "/"
}

func localPath(p string) bool {
	return strings.HasPrefix(p, "/") && !strings.HasPrefix(p, "//") && !strings.HasPrefix(p, `/\`) &&
		!strings.ContainsAny(p, "\r\n") && !strings.HasPrefix(p, "/switch-ui")
}
