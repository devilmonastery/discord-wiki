package client

import (
	"context"
	"strings"
	"testing"
	"time"
)

type stubTokenManager struct {
	token   string
	tokenID string
}

func (s *stubTokenManager) GetToken() (string, error)             { return s.token, nil }
func (s *stubTokenManager) GetTokenID() (string, error)           { return s.tokenID, nil }
func (s *stubTokenManager) SaveToken(token, tokenID string) error { return nil }
func (s *stubTokenManager) ClearToken() error                     { return nil }

// A credential whose manager reports no refresh capability must fail loudly;
// returning success here previously made callers retry a dead token forever.
func TestRefreshTokenErrorsWhenManagerCannotRefresh(t *testing.T) {
	a := NewAuthInterceptor(&stubTokenManager{token: "static", tokenID: ""}, "127.0.0.1:1")

	err := a.refreshToken(context.Background())
	if err == nil {
		t.Fatal("refreshToken() with empty token ID returned nil error; static credentials must report refresh as impossible")
	}
	if !strings.Contains(err.Error(), "does not support refresh") {
		t.Errorf("refreshToken() error = %q, want it to state the manager cannot refresh", err)
	}
}

// With a refreshable token ID present, refreshToken must proceed past the
// guard and attempt the RefreshToken RPC (which fails here against a dead
// address — any non-nil error other than the "does not support refresh"
// guard proves the call was reached).
func TestRefreshTokenProceedsWhenTokenIDPresent(t *testing.T) {
	a := NewAuthInterceptor(&stubTokenManager{token: "tok", tokenID: "id123"}, "127.0.0.1:1")

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	err := a.refreshToken(ctx)
	if err == nil {
		t.Fatal("refreshToken() against a dead server returned nil error, want RPC failure")
	}
	if strings.Contains(err.Error(), "does not support refresh") {
		t.Errorf("refreshToken() hit the non-refreshable guard despite token ID %q", "id123")
	}
}

func TestUnauthReasonClassifiesExpiredAndRejected(t *testing.T) {
	expired := makeJWT(t, map[string]any{"exp": time.Now().Add(-time.Hour).Unix()})
	valid := makeJWT(t, map[string]any{"exp": time.Now().Add(time.Hour).Unix()})

	if got := unauthReason(expired); got != "expired" {
		t.Errorf("unauthReason(past-exp token) = %q, want %q", got, "expired")
	}
	if got := unauthReason(valid); got != "rejected" {
		t.Errorf("unauthReason(future-exp token) = %q, want %q", got, "rejected")
	}
	if got := unauthReason("not-a-jwt"); got != "rejected" {
		t.Errorf("unauthReason(garbage) = %q, want %q", got, "rejected")
	}
}
