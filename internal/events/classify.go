// Package events classifies redirect requests and records them through a
// bounded, non-blocking pipeline so analytics never slow a valid redirect.
package events

import "strings"

// Classification is the broad, honest interpretation of one request. These
// are estimates from request metadata, not proof of a human.
type Classification struct {
	Class   string // likely_human | suspected_automation | head_request
	Device  string // mobile | tablet | desktop | bot | unknown
	OS      string
	Browser string
}

// botMarkers are case-insensitive substrings typical of crawlers, link
// previewers, prefetchers and command-line HTTP clients.
var botMarkers = []string{
	"bot", "crawl", "spider", "slurp", "preview", "facebookexternalhit",
	"slackbot", "whatsapp", "telegram", "discord", "linkedinbot", "pinterest",
	"curl/", "wget/", "python-requests", "python-urllib", "go-http-client",
	"java/", "httpclient", "headlesschrome", "phantomjs", "lighthouse", "axios/",
}

// Classify derives the classification fields for one request.
func Classify(method, userAgent string) Classification {
	if method == "HEAD" {
		// HEAD is typically a prefetch or link check, never a deliberate open.
		c := parseUA(userAgent)
		c.Class = "head_request"
		return c
	}
	ua := strings.ToLower(userAgent)
	if strings.TrimSpace(ua) == "" {
		return Classification{Class: "suspected_automation", Device: "unknown", OS: "unknown", Browser: "unknown"}
	}
	for _, m := range botMarkers {
		if strings.Contains(ua, m) {
			return Classification{Class: "suspected_automation", Device: "bot", OS: "unknown", Browser: "unknown"}
		}
	}
	c := parseUA(userAgent)
	c.Class = "likely_human"
	return c
}

func parseUA(userAgent string) Classification {
	ua := userAgent
	c := Classification{Device: "desktop", OS: "unknown", Browser: "unknown"}

	switch {
	case strings.Contains(ua, "iPad"), strings.Contains(ua, "Tablet"):
		c.Device = "tablet"
	case strings.Contains(ua, "Mobi"), strings.Contains(ua, "iPhone"), strings.Contains(ua, "Android"):
		c.Device = "mobile"
	case ua == "":
		c.Device = "unknown"
	}

	switch {
	case strings.Contains(ua, "Windows"):
		c.OS = "windows"
	case strings.Contains(ua, "Android"):
		c.OS = "android"
	case strings.Contains(ua, "iPhone"), strings.Contains(ua, "iPad"), strings.Contains(ua, "iPod"):
		c.OS = "ios"
	case strings.Contains(ua, "CrOS"):
		c.OS = "chromeos"
	case strings.Contains(ua, "Mac OS X"), strings.Contains(ua, "Macintosh"):
		c.OS = "macos"
	case strings.Contains(ua, "Linux"):
		c.OS = "linux"
	}

	switch {
	case strings.Contains(ua, "Edg/"), strings.Contains(ua, "EdgA/"), strings.Contains(ua, "EdgiOS/"):
		c.Browser = "edge"
	case strings.Contains(ua, "OPR/"), strings.Contains(ua, "Opera"):
		c.Browser = "opera"
	case strings.Contains(ua, "Firefox/"), strings.Contains(ua, "FxiOS/"):
		c.Browser = "firefox"
	case strings.Contains(ua, "Chrome/"), strings.Contains(ua, "CriOS/"):
		c.Browser = "chrome"
	case strings.Contains(ua, "Safari/"):
		c.Browser = "safari"
	}
	return c
}

// ReferrerHost returns only the host of a Referer header, never its path or
// query, so private URLs are not stored.
func ReferrerHost(referer string) string {
	if referer == "" {
		return ""
	}
	s := referer
	if i := strings.Index(s, "://"); i >= 0 {
		s = s[i+3:]
	}
	if i := strings.IndexAny(s, "/?#"); i >= 0 {
		s = s[:i]
	}
	if i := strings.LastIndex(s, "@"); i >= 0 {
		s = s[i+1:]
	}
	if len(s) > 253 {
		return ""
	}
	return strings.ToLower(s)
}
