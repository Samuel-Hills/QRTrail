// Package urlpolicy decides which destination URLs QRTrail will redirect to.
// It is applied when destinations are written and again at redirect time, so
// a bad value can never turn the public route into an open redirect.
package urlpolicy

import (
	"errors"
	"fmt"
	"net/url"
	"strings"
)

// MaxDestinationLength bounds stored destination URLs.
const MaxDestinationLength = 2048

// ErrUnsafeDestination is returned for destinations that are not allowed.
var ErrUnsafeDestination = errors.New("destination URL is not allowed")

// ValidateDestination returns the normalized destination or an error. Only
// https is accepted unless allowHTTP is set (development use). Userinfo,
// fragments-less control characters, and missing hosts are rejected.
func ValidateDestination(raw string, allowHTTP bool) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", fmt.Errorf("%w: empty", ErrUnsafeDestination)
	}
	if len(raw) > MaxDestinationLength {
		return "", fmt.Errorf("%w: longer than %d characters", ErrUnsafeDestination, MaxDestinationLength)
	}
	for _, r := range raw {
		if r < 0x20 || r == 0x7f || r == ' ' {
			return "", fmt.Errorf("%w: contains whitespace or control characters", ErrUnsafeDestination)
		}
	}
	u, err := url.Parse(raw)
	if err != nil {
		return "", fmt.Errorf("%w: %v", ErrUnsafeDestination, err)
	}
	switch strings.ToLower(u.Scheme) {
	case "https":
	case "http":
		if !allowHTTP {
			return "", fmt.Errorf("%w: http is disabled (set QRTRAIL_ALLOW_HTTP_DESTINATIONS=true for development)", ErrUnsafeDestination)
		}
	default:
		return "", fmt.Errorf("%w: scheme must be https", ErrUnsafeDestination)
	}
	if u.Host == "" || u.Hostname() == "" {
		return "", fmt.Errorf("%w: missing host", ErrUnsafeDestination)
	}
	if u.User != nil {
		return "", fmt.Errorf("%w: credentials in URL are not allowed", ErrUnsafeDestination)
	}
	u.Scheme = strings.ToLower(u.Scheme)
	return u.String(), nil
}
