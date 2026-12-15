package main

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/prometheus/client_golang/prometheus/promhttp"
	"github.com/spf13/cobra"

	discordpb "github.com/devilmonastery/hivemind/api/generated/go/discordpb"
	"github.com/devilmonastery/hivemind/bot/internal/bot"
	"github.com/devilmonastery/hivemind/bot/internal/config"
)

func newRunCommand() *cobra.Command {
	var (
		configPath  string
		logLevel    string
		logFormat   string
		metricsPort int
	)

	cmd := &cobra.Command{
		Use:   "run",
		Short: "Start the Discord bot",
		Long:  `Start the Discord bot and connect to Discord API. The bot will listen for commands and interactions.`,
		RunE: func(cmd *cobra.Command, args []string) error {
			// Load configuration first
			cfg, err := config.Load(configPath)
			if err != nil {
				return fmt.Errorf("failed to load config: %w", err)
			}

			// Use config file logging settings if not overridden by flags
			if !cmd.Flags().Changed("log-level") && cfg.Logging.Level != "" {
				logLevel = cfg.Logging.Level
			}
			if !cmd.Flags().Changed("log-format") && cfg.Logging.Format != "" {
				logFormat = cfg.Logging.Format
			}

			// Initialize logger
			log := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{
				Level: parseLogLevel(logLevel),
			}))
			if logFormat == "text" {
				log = slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{
					Level: parseLogLevel(logLevel),
				}))
			}

			// Set as global default logger so slog.Default() returns this configured logger
			slog.SetDefault(log)

			// Validate required configuration
			if cfg.Backend.ServiceToken == "" {
				return fmt.Errorf("backend.service_token is required - the bot cannot authenticate with the server without it. See example_bot.yaml for instructions on generating a service token")
			}

			log.Info("starting hivemind bot",
				slog.String("version", "0.1.0"),
				slog.String("config", configPath),
			)

			// Create bot instance
			b, err := bot.New(cfg, log)
			if err != nil {
				return fmt.Errorf("failed to create bot: %w", err)
			}

			// Generate instance ID for this bot replica
			instanceID := os.Getenv("HOSTNAME")
			if instanceID == "" {
				instanceID, _ = os.Hostname()
			}
			if instanceID == "" {
				instanceID = "unknown"
			}

			// Create gRPC-based sync coordinator
			discordClient := discordpb.NewDiscordServiceClient(b.GRPCConn().Conn())
			coordinator := bot.NewGuildSyncCoordinator(instanceID, discordClient)
			b.SetSyncCoordinator(coordinator)

			log.Info("sync coordinator initialized",
				slog.String("instance_id", instanceID))

			// Start the bot
			if err := b.Start(); err != nil {
				return fmt.Errorf("failed to start bot: %w", err)
			}

			log.Info("bot started successfully")
			go func() {
				metricsMux := http.NewServeMux()
				metricsMux.Handle("/metrics", promhttp.Handler())
				metricsMux.HandleFunc("/health", func(w http.ResponseWriter, r *http.Request) {
					if !b.GatewayHealthy() {
						http.Error(w, "Discord gateway unavailable", http.StatusServiceUnavailable)
						return
					}
					w.WriteHeader(http.StatusOK)
				})
				metricsMux.HandleFunc("/readyz", func(w http.ResponseWriter, r *http.Request) {
					if !b.GatewayHealthy() {
						http.Error(w, "Discord gateway unavailable", http.StatusServiceUnavailable)
						return
					}
					w.WriteHeader(http.StatusOK)
				})
				log.Info("starting metrics server", "address", ":9100")
				if metricsErr := http.ListenAndServe(":9100", metricsMux); metricsErr != nil {
					log.Error("metrics server failed", "error", metricsErr)
				}
			}()

			// Wait for interrupt signal
			stop := make(chan os.Signal, 1)
			signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
			<-stop

			log.Info("shutting down bot")

			// Graceful shutdown, bounded so we exit under the pod's 30s
			// termination grace period instead of being SIGKILLed (exit 137)
			// by a hung Discord/gRPC close.
			shutdownCtx, cancelShutdown := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancelShutdown()
			stopped := make(chan error, 1)
			go func() { stopped <- b.Stop(shutdownCtx) }()
			select {
			case err := <-stopped:
				if err != nil {
					log.Error("error during shutdown", slog.String("error", err.Error()))
					return err
				}
			case <-shutdownCtx.Done():
				log.Warn("graceful shutdown timed out after 20s; exiting without full cleanup")
			}

			log.Info("bot stopped")
			return nil
		},
	}

	cmd.Flags().StringVar(&configPath, "config", "", "Path to config file")
	cmd.Flags().StringVar(&logLevel, "log-level", "info", "Log level (debug, info, warn, error)")
	cmd.Flags().StringVar(&logFormat, "log-format", "json", "Log format (text, json)")
	cmd.Flags().IntVar(&metricsPort, "metrics-port", 0, "Metrics server port (default: 9100)")

	return cmd
}

func parseLogLevel(level string) slog.Level {
	switch level {
	case "debug":
		return slog.LevelDebug
	case "info":
		return slog.LevelInfo
	case "warn":
		return slog.LevelWarn
	case "error":
		return slog.LevelError
	default:
		return slog.LevelInfo
	}
}
