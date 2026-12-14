package app

import (
	"fmt"
	"math"
	"time"
	"unicode/utf8"
)

// cst is the site's display timezone (UTC+8). A fixed zone avoids a tzdata
// dependency inside minimal containers.
var cst = time.FixedZone("CST", 8*3600)

const (
	commentsPerPage = 10  // floors per post page (key "commmentPerPage")
	postsPerPage    = 100 // list pages
	maxListPages    = 100
	spacePageSize   = 15
)

type Role struct {
	ID          int    `json:"id,omitempty"`
	Name        string `json:"name"`
	DisplayText string `json:"display_text"`
	CreatedAt   string `json:"created_at,omitempty"`
}

type Member struct {
	ID             int64
	Name           string
	Email          *string
	Phone          *string
	PasswordHash   string
	Coin           int
	Stardust       int
	Bio            *string
	Signature      *string
	SignatureHTML  *string
	Readme         *string
	IsAdmin        bool
	TelegramID     *int64
	OTPSecret      *string
	OTPEnabled     bool
	CustomStyle    string
	StyleUpdated   *time.Time
	SuspendedUntil *time.Time
	HideAll        bool
	NPost          int
	NComment       int
	NFollows       int
	NFans          int
	NCollection    int
	CreatedAt      time.Time
	Roles          []Role
}

func (m *Member) Rank() int { return levelFromCoin(m.Coin) }

func (m *Member) HasRole(name string) bool {
	for _, r := range m.Roles {
		if r.Name == name {
			return true
		}
	}
	return false
}

// Admin reports moderator rights (flag or admin/creater role).
func (m *Member) Admin() bool {
	return m != nil && (m.IsAdmin || m.HasRole("admin") || m.HasRole("creater"))
}

func (m *Member) Suspended() bool {
	return m.SuspendedUntil != nil && m.SuspendedUntil.After(time.Now())
}

// levelFromCoin mirrors the client: max L in [0,6] with coin >= 100*L².
func levelFromCoin(coin int) int {
	if coin <= 0 {
		return 0
	}
	for l := 6; l >= 0; l-- {
		if float64(coin) >= 100*math.Pow(float64(l), 2) {
			return l
		}
	}
	return 0
}

type Category struct {
	Key           string `json:"key"`
	CnText        string `json:"cn_text"`
	Icon          string `json:"icon"`
	ShowInNav     bool   `json:"showInNav"`
	Description   string `json:"-"`
	AdminOnly     bool   `json:"adminOnly"`
	Customizable  bool   `json:"customizable"`
	ShowInIndex   bool   `json:"showInIndex"`
	LoginRequired bool   `json:"-"`
	PostFee       int    `json:"-"`
}

type MemberRef struct {
	ID   int64
	Name string
}

// ---- time helpers -------------------------------------------------------

func isoTime(t time.Time) string { return t.UTC().Format("2006-01-02T15:04:05.000Z") }

func fmtTime(t time.Time) string { return t.In(cst).Format("2006-01-02 15:04:05") }

func relTime(t time.Time) string {
	d := time.Since(t)
	if d < 0 {
		d = 0
	}
	switch {
	case d < time.Minute:
		return fmt.Sprintf("%ds ago", int(d.Seconds()))
	case d < time.Hour:
		return fmt.Sprintf("%dmin ago", int(d.Minutes()))
	case d < 24*time.Hour:
		h := int(d.Hours())
		return fmt.Sprintf("%dh %dmin ago", h, int(d.Minutes())-h*60)
	default:
		return fmt.Sprintf("%ddays ago", int(d.Hours()/24))
	}
}

func daysAgo(t time.Time) string {
	return fmt.Sprintf("%ddays ago", int(time.Since(t).Hours()/24))
}

// dayID counts CST days since 2022-10-07 (2026-12-13 => 1528, as observed).
func dayID(t time.Time) int {
	base := time.Date(2022, 10, 7, 0, 0, 0, 0, cst)
	tc := t.In(cst)
	day := time.Date(tc.Year(), tc.Month(), tc.Day(), 0, 0, 0, 0, cst)
	return int(day.Sub(base).Hours() / 24)
}

func cstDateKey(t time.Time) string { return t.In(cst).Format("20060102") }

// pageOfFloor returns the post page that contains a floor.
func pageOfFloor(floor int) int {
	if floor <= 0 {
		return 1
	}
	return (floor-1)/commentsPerPage + 1
}

func truncRunes(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	r := []rune(s)
	return string(r[:n])
}

func strPtr(s string) *string { return &s }

func derefStr(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}
