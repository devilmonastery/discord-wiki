package grpc

import (
	"fmt"
	"log/slog"
	"time"

	"github.com/devilmonastery/hivemind/bot/internal/config"
	"github.com/devilmonastery/hivemind/internal/client"
	"github.com/devilmonastery/hivemind/internal/pkg/metrics"
)

// NewClient creates a gRPC client for the bot to communicate with the backend
func NewClient(cfg *config.Config) (*client.Client, error) {
	// Build server address from config
	serverAddress := fmt.Sprintf("%s:%d", cfg.Backend.GRPCHost, cfg.Backend.GRPCPort)

	// Create token manager if service token is provided
	var tokenManager *StaticTokenManager
	if cfg.Backend.ServiceToken != "" {
		tokenManager = NewStaticTokenManager(cfg.Backend.ServiceToken)
		reportServiceTokenExpiry(cfg.Backend.ServiceToken)
	}

	// Create gRPC client with or without authentication
	grpcClient, err := client.NewClient(serverAddress, cfg.Backend.GRPCHost, tokenManager)
	if err != nil {
		return nil, fmt.Errorf("failed to create gRPC client: %w", err)
	}

	return grpcClient, nil
}

// reportServiceTokenExpiry surfaces the static service token's expiry at
// startup (log + gauge). A static token cannot refresh itself, so an expired
// or near-expired credential must be visible without waiting for two weeks of
// authentication failures.
func reportServiceTokenExpiry(token string) {
	exp, err := client.TokenExpiry(token)
	if err != nil {
		slog.Warn("could not parse service token expiry", slog.String("error", err.Error()))
		return
	}
	metrics.TokenExpiryTimestamp.WithLabelValues("backend-service").Set(float64(exp.Unix()))
	attrs := []any{
		slog.Time("expiry", exp),
		slog.Duration("time_remaining", time.Until(exp)),
	}
	if !exp.After(time.Now()) {
		slog.Error("service token is EXPIRED; every backend call will fail authentication until the credential is rotated", attrs...)
	} else if time.Until(exp) < 30*24*time.Hour {
		slog.Warn("service token expires within 30 days", attrs...)
	} else {
		slog.Info("service token expiry", attrs...)
	}
}
