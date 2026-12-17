package ids

import "testing"

func TestPublicIDFormatAndUniqueness(t *testing.T) {
	seen := make(map[string]bool, 20000)
	for i := 0; i < 20000; i++ {
		id, err := NewPublicID()
		if err != nil {
			t.Fatal(err)
		}
		if !ValidPublicID(id) {
			t.Fatalf("generated invalid id %q", id)
		}
		if seen[id] {
			t.Fatalf("duplicate id %q", id)
		}
		seen[id] = true
	}
}

func TestValidPublicIDRejects(t *testing.T) {
	for _, s := range []string{"", "short", "abcdefghijkl", "ABCDEFGHIJK0", "ABCDEFGHIJKLM", "../../etc/x"} {
		if ValidPublicID(s) {
			t.Errorf("ValidPublicID(%q) = true, want false", s)
		}
	}
}

func TestHashSecretIsStableAndNotPlain(t *testing.T) {
	a, b := HashSecret("token"), HashSecret("token")
	if a != b || a == "token" || len(a) != 64 {
		t.Fatalf("unexpected hash %q", a)
	}
}
