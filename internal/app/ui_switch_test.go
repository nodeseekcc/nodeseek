package app

import (
	"net/http/httptest"
	"testing"

	"nodeseek/internal/config"
)

func TestSwitchUI(t *testing.T) {
	a := &App{cfg: &config.Config{}}
	cases := []struct {
		url, referer, cookie, loc string
		code                      int
	}{
		{"/switch-ui?to=classic", "http://example.com/post-5-1?x=1", "ui=classic", "/post-5-1?x=1", 303},
		{"/switch-ui?to=new&next=/space/3", "", "ui=", "/space/3", 303},
		{"/switch-ui?to=classic&next=//evil.com", "http://evil.com/a", "ui=classic", "/", 303},
		{"/switch-ui?to=classic&next=/\\evil.com", "", "ui=classic", "/", 303},
		{"/switch-ui?to=new", "http://example.com/switch-ui?to=new", "ui=", "/", 303},
		{"/switch-ui?to=dark", "", "", "", 400},
	}
	for _, c := range cases {
		r := httptest.NewRequest("GET", "http://example.com"+c.url, nil)
		if c.referer != "" {
			r.Header.Set("Referer", c.referer)
		}
		w := httptest.NewRecorder()
		a.switchUI(w, r)
		if w.Code != c.code || w.Header().Get("Location") != c.loc {
			t.Errorf("%s: got %d %q, want %d %q", c.url, w.Code, w.Header().Get("Location"), c.code, c.loc)
		}
		if got := w.Header().Get("Set-Cookie"); c.cookie != "" && (len(got) < len(c.cookie) || got[:len(c.cookie)] != c.cookie) {
			t.Errorf("%s: cookie %q", c.url, got)
		}
	}
}
