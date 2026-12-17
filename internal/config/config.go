// Package config loads server settings from environment variables.
package config

import (
	"fmt"
	"net/url"
	"os"
	"strconv"
	"strings"
)

// Config holds server runtime settings. See docs/configuration.md.
type Config struct {
	// Listen is the TCP address the HTTP server binds to.
	Listen string
	// DataDir holds the SQLite database.
	DataDir string
	// RedirectBaseURL is the public prefix encoded into every QR code,
	// e.g. https://qr.example.com/r/. It always ends with a slash.
	RedirectBaseURL string
	// AllowHTTPDestinations permits http:// destinations (development only).
	AllowHTTPDestinations bool
	// MaxCodesPerJob bounds a single generation request.
	MaxCodesPerJob int
	// SecureCookies is derived from RedirectBaseURL: https implies Secure cookies.
	SecureCookies bool
}

// Load reads configuration from the environment and validates it.
func Load() (Config, error) {
	c := Config{
		Listen:                env("QRTRAIL_LISTEN", "127.0.0.1:8080"),
		DataDir:               env("QRTRAIL_DATA_DIR", "./data"),
		RedirectBaseURL:       env("QRTRAIL_REDIRECT_BASE_URL", "http://localhost:8080/r/"),
		AllowHTTPDestinations: envBool("QRTRAIL_ALLOW_HTTP_DESTINATIONS", false),
	}
	max, err := envInt("QRTRAIL_MAX_CODES_PER_JOB", 10000)
	if err != nil {
		return c, err
	}
	c.MaxCodesPerJob = max
	if c.MaxCodesPerJob < 1 {
		return c, fmt.Errorf("QRTRAIL_MAX_CODES_PER_JOB must be positive")
	}

	u, err := url.Parse(c.RedirectBaseURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return c, fmt.Errorf("QRTRAIL_REDIRECT_BASE_URL must be an absolute http(s) URL")
	}
	if u.Scheme == "http" && !strings.Contains(u.Host, "localhost") && !strings.HasPrefix(u.Host, "127.0.0.1") {
		return c, fmt.Errorf("QRTRAIL_REDIRECT_BASE_URL must use https outside local development")
	}
	if !strings.HasSuffix(c.RedirectBaseURL, "/") {
		c.RedirectBaseURL += "/"
	}
	c.SecureCookies = u.Scheme == "https"
	return c, nil
}

func env(key, def string) string {
	if v, ok := os.LookupEnv(key); ok && v != "" {
		return v
	}
	return def
}

func envBool(key string, def bool) bool {
	v, ok := os.LookupEnv(key)
	if !ok || v == "" {
		return def
	}
	b, err := strconv.ParseBool(v)
	if err != nil {
		return def
	}
	return b
}

func envInt(key string, def int) (int, error) {
	v, ok := os.LookupEnv(key)
	if !ok || v == "" {
		return def, nil
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return 0, fmt.Errorf("%s must be an integer: %w", key, err)
	}
	return n, nil
}
