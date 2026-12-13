package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/Drewron0/bioverse-backend/internal/platform/config"
	"github.com/Drewron0/bioverse-backend/internal/platform/database"
	"github.com/Drewron0/bioverse-backend/internal/platform/store"
	"github.com/Drewron0/bioverse-backend/internal/worker"
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "failed to load configuration: %v\n", err)
		os.Exit(1)
	}

	opts := &slog.HandlerOptions{Level: slog.LevelInfo}
	var handler slog.Handler
	if cfg.App.Environment == "production" || cfg.App.Environment == "staging" {
		handler = slog.NewJSONHandler(os.Stdout, opts)
	} else {
		handler = slog.NewTextHandler(os.Stdout, opts)
	}
	appLogger := slog.New(handler)
	slog.SetDefault(appLogger)

	appLogger.Info("starting BioVerse background worker",
		slog.String("app", cfg.App.Name),
		slog.String("env", cfg.App.Environment),
	)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	pool, err := database.NewPool(ctx, cfg.Database)
	if err != nil {
		appLogger.Error("worker database pool connection failed", slog.String("error", err.Error()))
		os.Exit(1)
	}
	defer pool.Close()

	queries := store.New(pool)
	jobRunner := worker.NewJobRunner(pool, queries, appLogger)

	// Background ticker for expired checkouts cleanup (every 1 minute)
	expiredTicker := time.NewTicker(1 * time.Minute)
	defer expiredTicker.Stop()

	// Background ticker for subscription billing checks (every 1 hour)
	subscriptionTicker := time.NewTicker(1 * time.Hour)
	defer subscriptionTicker.Stop()

	// Background ticker for expired/revoked token cleanup (every 6 hours)
	tokenCleanupTicker := time.NewTicker(6 * time.Hour)
	defer tokenCleanupTicker.Stop()

	// Daily maintenance ticker for pet health decay and UU PDP anonymisation (every 24 hours)
	dailyTicker := time.NewTicker(24 * time.Hour)
	defer dailyTicker.Stop()

	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case <-expiredTicker.C:
				jobCtx, jobCancel := context.WithTimeout(context.Background(), 30*time.Second)
				_, err := jobRunner.ProcessExpiredDonations(jobCtx, 50)
				logJobError(appLogger, "process_expired_donations", err)
				jobCancel()
			case <-subscriptionTicker.C:
				jobCtx, jobCancel := context.WithTimeout(context.Background(), 30*time.Second)
				_, err := jobRunner.ProcessDueSubscriptions(jobCtx, 50)
				logJobError(appLogger, "process_due_subscriptions", err)
				jobCancel()
			case <-tokenCleanupTicker.C:
				jobCtx, jobCancel := context.WithTimeout(context.Background(), 30*time.Second)
				_, err := jobRunner.CleanupExpiredTokens(jobCtx)
				logJobError(appLogger, "cleanup_expired_tokens", err)
				jobCancel()
			case <-dailyTicker.C:
				jobCtx, jobCancel := context.WithTimeout(context.Background(), 60*time.Second)
				_, decayErr := jobRunner.DecayPetHealth(jobCtx)
				logJobError(appLogger, "decay_pet_health", decayErr)
				_, anonErr := jobRunner.AnonymiseDeletedUsers(jobCtx)
				logJobError(appLogger, "anonymise_deleted_users", anonErr)
				_, fxErr := jobRunner.RefreshExchangeRates(jobCtx)
				logJobError(appLogger, "refresh_exchange_rates", fxErr)
				jobCancel()
			}
		}
	}()

	shutdown := make(chan os.Signal, 1)
	signal.Notify(shutdown, os.Interrupt, syscall.SIGTERM)

	appLogger.Info("worker engine running, active schedules: expired checkouts (1m), subscription billing (1h), token cleanup (6h), pet health decay & UU PDP anonymisation & exchange rates (24h)")

	<-shutdown
	appLogger.Info("shutting down worker gracefully...")
	cancel()

	appLogger.Info("worker stopped successfully")
}

// logJobError surfaces a failed scheduled job. Without this a broken daily job
// (UU PDP anonymisation in particular) would fail silently in production.
func logJobError(logger *slog.Logger, job string, err error) {
	if err == nil {
		return
	}
	logger.Error("scheduled job failed", slog.String("job", job), slog.String("error", err.Error()))
}
