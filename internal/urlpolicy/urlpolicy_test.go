package urlpolicy

import (
	"errors"
	"testing"
)

func TestValidateDestination(t *testing.T) {
	ok := []string{"https://example.com", "https://example.com/offer?utm_source=qr", "HTTPS://Example.com/a"}
	for _, u := range ok {
		if _, err := ValidateDestination(u, false); err != nil {
			t.Errorf("ValidateDestination(%q) unexpected error: %v", u, err)
		}
	}
	bad := []string{
		"", "http://example.com", "javascript:alert(1)", "data:text/html,hi", "file:///etc/passwd",
		"ftp://example.com", "https://", "https://user:pw@example.com", "https://exa mple.com",
		"https://example.com/\nX-Injected: 1", "//evil.example", "/relative/path",
	}
	for _, u := range bad {
		_, err := ValidateDestination(u, false)
		if !errors.Is(err, ErrUnsafeDestination) {
			t.Errorf("ValidateDestination(%q) should be rejected, got %v", u, err)
		}
	}
}

func TestHTTPAllowedOnlyWhenConfigured(t *testing.T) {
	if _, err := ValidateDestination("http://localhost:9000/x", true); err != nil {
		t.Fatalf("http should be allowed when enabled: %v", err)
	}
}

func TestLengthLimit(t *testing.T) {
	long := "https://example.com/" + string(make([]byte, MaxDestinationLength))
	if _, err := ValidateDestination(long, false); err == nil {
		t.Fatal("overlong destination must be rejected")
	}
}
