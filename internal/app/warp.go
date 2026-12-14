package app

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"golang.org/x/net/proxy"
)

// Only the SOCKS endpoint is resolved locally. Destination names are passed
// verbatim to SOCKS5, including for the WARP check. Never use ProxyFromEnvironment.
type warpEgress struct {
	socks     proxy.ContextDialer
	probe     *http.Client
	transport *http.Transport
}

func newWarp(raw string) (*warpEgress, error) {
	w := &warpEgress{}
	w.transport = &http.Transport{DialContext: w.dial, TLSHandshakeTimeout: 10 * time.Second, IdleConnTimeout: 45 * time.Second, ForceAttemptHTTP2: true}
	if raw == "" {
		return w, nil
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "socks5h" && u.Scheme != "socks5") || u.Hostname() == "" || u.Port() == "" || u.Path != "" || u.RawQuery != "" || u.Fragment != "" {
		return nil, errors.New("WARP_PROXY must be socks5h://[user:password@]host:port")
	}
	var auth *proxy.Auth
	if u.User != nil {
		pass, _ := u.User.Password()
		auth = &proxy.Auth{User: u.User.Username(), Password: pass}
	}
	d, err := proxy.SOCKS5("tcp", u.Host, auth, &net.Dialer{Timeout: 10 * time.Second})
	if err != nil {
		return nil, err
	}
	w.socks = d.(proxy.ContextDialer)
	w.probe = &http.Client{
		Transport: &http.Transport{DialContext: w.socks.DialContext, DisableKeepAlives: true},
		Timeout:   10 * time.Second, CheckRedirect: noRedirect,
	}
	return w, nil
}

func noRedirect(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }

func (w *warpEgress) dial(ctx context.Context, network, address string) (net.Conn, error) {
	if w.socks == nil {
		return nil, errors.New("external connection blocked: WARP_PROXY missing")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://www.cloudflare.com/cdn-cgi/trace", nil)
	if err != nil {
		return nil, err
	}
	resp, err := w.probe.Do(req)
	if err != nil {
		return nil, errors.New("WARP check unavailable")
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if err == nil && resp.StatusCode == 200 {
		for _, field := range strings.Fields(string(data)) {
			if field == "warp=on" || field == "warp=plus" {
				dialCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
				defer cancel()
				return w.socks.DialContext(dialCtx, network, address)
			}
		}
	}
	return nil, errors.New("WARP check failed: external connection blocked")
}
