package app

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"

	"golang.org/x/net/html"
)

const nsOrigin = "https://www.nodeseek.com"

type nsHTTPError int

func (e nsHTTPError) Error() string { return fmt.Sprintf("NodeSeek HTTP %d", e) }

// Paths are built here from numeric ids only. Do not follow links supplied
// by authors or forward visitor headers, credentials or cookies.
func (a *App) nsGet(ctx context.Context, path string) ([]byte, error) {
	return a.nsRequest(ctx, nsOrigin+path)
}

func (a *App) nsRequest(ctx context.Context, target string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", target, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "ForumSync/1.0")
	req.Header.Set("Cache-Control", "no-cache")
	resp, err := a.ns.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, nsHTTPError(resp.StatusCode)
	}
	const limit = 6 << 20
	b, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if len(b) > limit {
		return nil, errors.New("oversized NodeSeek response")
	}
	return b, err
}

func attr(n *html.Node, key string) string {
	for _, a := range n.Attr {
		if a.Key == key {
			return a.Val
		}
	}
	return ""
}

func hasClass(n *html.Node, class string) bool {
	for _, c := range strings.Fields(attr(n, "class")) {
		if c == class {
			return true
		}
	}
	return false
}

var nsPostLink = regexp.MustCompile(`^/post-([1-9][0-9]*)-1(?:[?#].*)?$`)

type nsListing struct {
	id       int64
	activity string
}

func parseNSList(b []byte) ([]nsListing, error) {
	root, err := html.Parse(bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	var list []nsListing
	for n := range root.Descendants() {
		if n.Data != "li" || !hasClass(n, "post-list-item") {
			continue
		}
		var item nsListing
		for child := range n.Descendants() {
			switch child.Data {
			case "a":
				href := strings.TrimPrefix(attr(child, "href"), nsOrigin)
				if m := nsPostLink.FindStringSubmatch(href); m != nil && item.id == 0 {
					if id, err := strconv.ParseInt(m[1], 10, 64); err == nil {
						item.id = id
					}
				}
				if hasClass(child, "info-last-comment-time") {
					item.activity = href
				}
			case "time":
				item.activity += "|" + attr(child, "datetime")
			}
		}
		if item.id > 0 {
			list = append(list, item)
		}
	}
	if len(list) == 0 {
		return nil, errors.New("no public topics in NodeSeek list")
	}
	return list, nil
}

// Only decode the JSON data used by the site. Remote HTML and scripts are
// never executed or copied into local posts.
type nsThread struct {
	ID       int64 `json:"postId"`
	Page     int   `json:"postPage"`
	Pages    int   `json:"postPageCount"`
	Title    string
	Rank     int
	Category string
	Comments []nsComment
}

type nsComment struct {
	ID     int64 `json:"commentId"`
	Floor  int   `json:"floorIndex"`
	Poster struct {
		UID  int64
		Name string
	}
	Time     struct{ CreatedDate string }
	Markdown string
	Blocked  bool
	Hot      bool
	Pined    bool
}

func parseNSThread(b []byte, id int64, page int) (nsThread, error) {
	var data struct{ PostData nsThread }
	z := html.NewTokenizer(bytes.NewReader(b))
	for {
		typ := z.Next()
		if typ == html.ErrorToken {
			break
		}
		if typ != html.StartTagToken {
			continue
		}
		tok := z.Token()
		if tok.Data != "script" {
			continue
		}
		for _, a := range tok.Attr {
			if a.Key != "id" || a.Val != "temp-script" {
				continue
			}
			if z.Next() != html.TextToken {
				break
			}
			raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(z.Text())))
			if err != nil || json.Unmarshal(raw, &data) != nil {
				return nsThread{}, errors.New("bad NodeSeek post data")
			}
			p := data.PostData
			if p.ID != id || p.Page != page || p.Pages < page || p.Pages > 100000 || p.Rank != 0 || len(p.Comments) > 500 {
				return nsThread{}, errors.New("unexpected or restricted NodeSeek post")
			}
			return p, nil
		}
	}
	return nsThread{}, errors.New("missing NodeSeek post data")
}

func (a *App) nsHasProof(ctx context.Context, remote int64, link string) (bool, error) {
	data, err := a.nsGet(ctx, "/api/account/getInfo/"+itoa(remote)+"?readme=1")
	if err != nil {
		return false, err
	}
	var profile struct {
		Success bool
		Detail  struct {
			ID     flexInt `json:"member_id"`
			Readme string
		}
	}
	if json.Unmarshal(data, &profile) != nil || !profile.Success || profile.Detail.ID.V != remote {
		return false, errors.New("unverified NodeSeek profile")
	}
	for _, line := range strings.Split(profile.Detail.Readme, "\n") {
		if strings.TrimSpace(line) == link {
			return true, nil
		}
	}
	return false, nil
}
