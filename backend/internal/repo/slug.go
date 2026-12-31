package repo

import (
	"crypto/rand"
	"strings"
	"time"
)

const (
	slugSuffixLen   = 6
	slugBaseMaxLen  = 48
	slugSuffixChars = "abcdefghijklmnopqrstuvwxyz0123456789"
	defaultSlugBase = "work"
)

// GenerateSlug builds an ASCII-safe slug from title plus a random 6-char suffix.
// Titles without ASCII letters/digits fall back to "work-<suffix>".
func GenerateSlug(title string) string {
	return buildSlug(title, randomSlugSuffix())
}

func buildSlug(title, suffix string) string {
	base := slugBase(title)
	if base == "" {
		base = defaultSlugBase
	}
	return base + "-" + suffix
}

func slugBase(title string) string {
	var b strings.Builder
	b.Grow(len(title))
	lastDash := false
	for _, r := range title {
		if r >= 'A' && r <= 'Z' {
			r += 'a' - 'A'
		}
		switch {
		case (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9'):
			b.WriteRune(r)
			lastDash = false
		case !lastDash && b.Len() > 0:
			b.WriteByte('-')
			lastDash = true
		}
	}
	out := strings.Trim(b.String(), "-")
	if len(out) > slugBaseMaxLen {
		out = out[:slugBaseMaxLen]
		out = strings.Trim(out, "-")
	}
	return out
}

func randomSlugSuffix() string {
	buf := make([]byte, slugSuffixLen)
	if _, err := rand.Read(buf); err != nil {
		seed := uint64(time.Now().UnixNano())
		for i := range buf {
			seed = seed*6364136223846793005 + 1442695040888963407
			buf[i] = byte(seed >> 33)
		}
	}
	var b strings.Builder
	b.Grow(slugSuffixLen)
	for _, v := range buf {
		b.WriteByte(slugSuffixChars[int(v)%len(slugSuffixChars)])
	}
	return b.String()
}
