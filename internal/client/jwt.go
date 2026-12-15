package client

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// TokenExpiry returns the 'exp' claim of an unverified JWT. It performs no
// signature validation; it exists only so callers can log/expose when a
// configured long-lived token stops working (e.g. at startup, or as a
// Prometheus expiry gauge). Returns an error if the token is not a JWT with a
// parseable numeric 'exp'.
func TokenExpiry(token string) (time.Time, error) {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return time.Time{}, fmt.Errorf("not a JWT: expected 3 dot-separated segments, got %d", len(parts))
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		// Tolerate padded tokens.
		payload, err = base64.URLEncoding.DecodeString(parts[1])
		if err != nil {
			return time.Time{}, fmt.Errorf("decoding JWT payload: %w", err)
		}
	}
	var claims struct {
		Exp *int64 `json:"exp"`
	}
	if err := json.Unmarshal(payload, &claims); err != nil {
		return time.Time{}, fmt.Errorf("parsing JWT claims: %w", err)
	}
	if claims.Exp == nil {
		return time.Time{}, fmt.Errorf("JWT has no 'exp' claim")
	}
	return time.Unix(*claims.Exp, 0).UTC(), nil
}
