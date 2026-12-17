// Package cli implements the qrtrail command-line client. Every command calls
// the management API; the CLI never reads the database or computes analytics.
package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Exit codes.
const (
	ExitOK    = 0
	ExitError = 1
	ExitUsage = 2
)

// fileConfig is the per-user CLI configuration. The file is written 0600.
type fileConfig struct {
	Server string `json:"server"`
	Token  string `json:"token"`
}

func configPath() (string, error) {
	if p := os.Getenv("QRTRAIL_CONFIG"); p != "" {
		return p, nil
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "qrtrail", "config.json"), nil
}

func loadConfig() (fileConfig, error) {
	var c fileConfig
	p, err := configPath()
	if err != nil {
		return c, err
	}
	b, err := os.ReadFile(p)
	if errors.Is(err, os.ErrNotExist) {
		return c, nil
	}
	if err != nil {
		return c, err
	}
	return c, json.Unmarshal(b, &c)
}

func saveConfig(c fileConfig) error {
	p, err := configPath()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	b, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(p, b, 0o600)
}

// client talks to one QRTrail server. Environment variables override the
// saved configuration: QRTRAIL_SERVER and QRTRAIL_TOKEN.
type client struct {
	base  string
	token string
	http  *http.Client
}

func newClient() (*client, error) {
	cfg, err := loadConfig()
	if err != nil {
		return nil, err
	}
	base := firstNonEmpty(os.Getenv("QRTRAIL_SERVER"), cfg.Server)
	token := firstNonEmpty(os.Getenv("QRTRAIL_TOKEN"), cfg.Token)
	if base == "" {
		return nil, usageError("no server configured; run 'qrtrail login --server URL --username NAME' or set QRTRAIL_SERVER")
	}
	if token == "" {
		return nil, usageError("not signed in; run 'qrtrail login' or set QRTRAIL_TOKEN")
	}
	return newClientFor(base, token), nil
}

func newClientFor(base, token string) *client {
	return &client{
		base:  strings.TrimRight(base, "/"),
		token: token,
		http:  &http.Client{Timeout: 60 * time.Second},
	}
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}

// apiErr is returned for non-2xx responses.
type apiErr struct {
	Status  int
	Code    string
	Message string
}

func (e *apiErr) Error() string {
	return fmt.Sprintf("server error (%d %s): %s", e.Status, e.Code, e.Message)
}

type usageErr struct{ msg string }

func (e *usageErr) Error() string { return e.msg }

func usageError(msg string) error { return &usageErr{msg: msg} }

// do performs a request. body and out may be nil.
func (c *client) do(method, path string, body any, out any) error {
	var rdr io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		rdr = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, c.base+"/api/v1"+path, rdr)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("cannot reach %s: %w", c.base, err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode >= 300 {
		var wrapped struct {
			Error struct {
				Code    string `json:"code"`
				Message string `json:"message"`
			} `json:"error"`
		}
		_ = json.Unmarshal(data, &wrapped)
		msg := wrapped.Error.Message
		if msg == "" {
			msg = http.StatusText(resp.StatusCode)
		}
		return &apiErr{Status: resp.StatusCode, Code: wrapped.Error.Code, Message: msg}
	}
	if out != nil && len(data) > 0 {
		if err := json.Unmarshal(data, out); err != nil {
			return fmt.Errorf("decode server response: %w", err)
		}
	}
	return nil
}

// escape path-escapes a reference segment.
func escape(s string) string { return url.PathEscape(s) }
