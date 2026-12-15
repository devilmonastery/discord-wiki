package client

import (
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// makeJWT builds an unsigned JWT-shaped token with the given payload claims.
func makeJWT(t *testing.T, claims map[string]any) string {
	t.Helper()
	payload, err := json.Marshal(claims)
	if err != nil {
		t.Fatalf("failed to marshal test claims: %v", err)
	}
	header := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"HS256","typ":"JWT"}`))
	body := base64.RawURLEncoding.EncodeToString(payload)
	return header + "." + body + ".signature"
}

func TestTokenExpiryReturnsExpClaim(t *testing.T) {
	want := time.Unix(1893456000, 0).UTC() // 2030-01-01
	tok := makeJWT(t, map[string]any{"exp": want.Unix(), "sub": "bot"})

	got, err := TokenExpiry(tok)
	if err != nil {
		t.Fatalf("TokenExpiry(%q) returned error: %v", tok, err)
	}
	if !got.Equal(want) {
		t.Errorf("TokenExpiry() = %s, want %s", got, want)
	}
}

func TestTokenExpiryRejectsNonJWT(t *testing.T) {
	for _, s := range []string{"", "opaque-token", "a.b"} {
		if _, err := TokenExpiry(s); err == nil {
			t.Errorf("TokenExpiry(%q) = nil error, want parse failure for non-JWT input", s)
		}
	}
}

func TestTokenExpiryRejectsMissingExp(t *testing.T) {
	tok := makeJWT(t, map[string]any{"sub": "bot"})
	if _, err := TokenExpiry(tok); err == nil || !strings.Contains(err.Error(), "exp") {
		t.Errorf("TokenExpiry() error = %v, want it to mention the missing 'exp' claim", err)
	}
}
