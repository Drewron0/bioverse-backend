package worker

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/Drewron0/bioverse-backend/internal/platform/database"
	"github.com/Drewron0/bioverse-backend/internal/platform/decimalutil"
	"github.com/Drewron0/bioverse-backend/internal/platform/store"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shopspring/decimal"
)

// JobRunner coordinates automated background tasks and maintenance routines.
type JobRunner struct {
	pool   *pgxpool.Pool
	store  store.Querier
	logger *slog.Logger
}

// NewJobRunner constructs a background job runner.
func NewJobRunner(pool *pgxpool.Pool, q store.Querier, logger *slog.Logger) *JobRunner {
	if logger == nil {
		logger = slog.Default()
	}
	return &JobRunner{
		pool:   pool,
		store:  q,
		logger: logger,
	}
}

// ProcessExpiredDonations releases locked points and expires abandoned checkouts.
func (j *JobRunner) ProcessExpiredDonations(ctx context.Context, batchSize int32) (int, error) {
	if batchSize <= 0 {
		batchSize = 50
	}

	expiredDonations, err := j.store.ListExpiredPendingDonations(ctx, batchSize)
	if err != nil {
		return 0, fmt.Errorf("failed to list expired pending donations: %w", err)
	}

	processedCount := 0
	for _, d := range expiredDonations {
		err := database.WithTx(ctx, j.pool, func(tx pgx.Tx) error {
			txStore := store.New(tx)

			_, err := txStore.MarkDonationExpired(ctx, d.ID)
			if err != nil {
				return fmt.Errorf("failed to mark donation %s expired: %w", d.ID, err)
			}

			if d.IsPointsLocked && d.PointsUsed > 0 {
				upUser, err := txStore.UnlockUserPoints(ctx, store.UnlockUserPointsParams{
					ID:                  d.UserID,
					LockedPointsBalance: d.PointsUsed,
				})
				if err != nil {
					return fmt.Errorf("failed to unlock points for user %s: %w", d.UserID, err)
				}

				ledgerID, _ := uuid.NewV7()
				_, err = txStore.CreatePointLedgerEntry(ctx, store.CreatePointLedgerEntryParams{
					ID:              ledgerID,
					UserID:          d.UserID,
					TransactionType: store.PointTxTypeUnlockDonation,
					Amount:          d.PointsUsed,
					BalanceAfter:    upUser.PointsBalance,
					ReferenceType:   "donation_expired",
					ReferenceID:     d.ID,
					Description:     "Unlocked points from expired donation checkout session",
				})
				if err != nil {
					return fmt.Errorf("failed to record unlock point ledger: %w", err)
				}
			}

			return nil
		})
		if err != nil {
			j.logger.Error("failed to process expired donation", slog.String("donation_id", d.ID.String()), slog.String("error", err.Error()))
			continue
		}
		processedCount++
	}

	if processedCount > 0 {
		j.logger.Info("expired checkout cleanup cycle completed", slog.Int("processed_count", processedCount))
	}
	return processedCount, nil
}

// ProcessDueSubscriptions scans for recurring subscriptions that are due for billing and advances their cycle.
//
// NOTE: Demo / staging simulation only, bukan penagihan finansial nyata.
// Pada fase staging ini, fungsi worker menaikkan completed_cycles dan menggeser next_billing_date
// untuk memfasilitasi lifecycle testing frontend. Di environment production, pembuatan langganan
// mengembalikan HTTP 503 (NOT_AVAILABLE) sampai gateway penagihan tokenized recurring Xendit
// diintegrasikan secara penuh pada Fase 7.
func (j *JobRunner) ProcessDueSubscriptions(ctx context.Context, batchSize int32) (int, error) {
	if batchSize <= 0 {
		batchSize = 50
	}

	today := pgtype.Date{
		Time:  time.Now().UTC(),
		Valid: true,
	}

	dueSubs, err := j.store.ListDueSubscriptions(ctx, store.ListDueSubscriptionsParams{
		NextBillingDate: today,
		Limit:           batchSize,
	})
	if err != nil {
		return 0, fmt.Errorf("failed to list due subscriptions: %w", err)
	}

	processedCount := 0
	for _, sub := range dueSubs {
		err := database.WithTx(ctx, j.pool, func(tx pgx.Tx) error {
			txStore := store.New(tx)

			nextBilling := time.Now().UTC().AddDate(0, 1, 0)
			if sub.Frequency == store.SubscriptionFrequencyWeekly {
				nextBilling = time.Now().UTC().AddDate(0, 0, 7)
			} else if sub.Frequency == store.SubscriptionFrequencyYearly {
				nextBilling = time.Now().UTC().AddDate(1, 0, 0)
			}

			nextDate := pgtype.Date{
				Time:  time.Date(nextBilling.Year(), nextBilling.Month(), nextBilling.Day(), 0, 0, 0, 0, time.UTC),
				Valid: true,
			}

			_, err := txStore.AdvanceSubscriptionBillingCycle(ctx, store.AdvanceSubscriptionBillingCycleParams{
				ID:              sub.ID,
				NextBillingDate: nextDate,
			})
			if err != nil {
				return fmt.Errorf("failed to advance subscription billing cycle: %w", err)
			}

			return nil
		})
		if err != nil {
			j.logger.Error("failed to process due subscription", slog.String("subscription_id", sub.ID.String()), slog.String("error", err.Error()))
			continue
		}
		processedCount++
	}

	if processedCount > 0 {
		j.logger.Info("subscription billing check cycle completed (demo only, cycle advanced without live monetary charge)", slog.Int("processed_count", processedCount))
	}
	return processedCount, nil
}


// DecayPetHealth reduces health_percent by 5 for virtual pets without care in the last 24 hours.
func (j *JobRunner) DecayPetHealth(ctx context.Context) (int64, error) {
	affected, err := j.store.DecayInactivePetHealth(ctx)
	if err != nil {
		return 0, fmt.Errorf("failed to decay inactive pet health: %w", err)
	}
	if affected > 0 {
		j.logger.Info("daily pet health decay completed", slog.Int64("affected_pets", affected))
	}
	return affected, nil
}

// CleanupExpiredTokens purges expired and revoked user/admin tokens older than 7 days.
func (j *JobRunner) CleanupExpiredTokens(ctx context.Context) (int64, error) {
	userDeleted, err := j.store.CleanupExpiredUserTokens(ctx)
	if err != nil {
		return 0, fmt.Errorf("failed to cleanup expired user tokens: %w", err)
	}
	adminDeleted, err := j.store.CleanupExpiredAdminTokens(ctx)
	if err != nil {
		return userDeleted, fmt.Errorf("failed to cleanup expired admin tokens: %w", err)
	}
	total := userDeleted + adminDeleted
	if total > 0 {
		j.logger.Info("expired token cleanup completed",
			slog.Int64("user_tokens_deleted", userDeleted),
			slog.Int64("admin_tokens_deleted", adminDeleted),
		)
	}
	return total, nil
}

// AnonymiseDeletedUsers scrubs PII from soft-deleted accounts past the 30-day UU PDP retention window.
func (j *JobRunner) AnonymiseDeletedUsers(ctx context.Context) (int64, error) {
	affected, err := j.store.AnonymiseDeletedUsers(ctx)
	if err != nil {
		return 0, fmt.Errorf("failed to anonymise deleted users: %w", err)
	}
	if affected > 0 {
		j.logger.Info("UU PDP deleted user anonymisation completed", slog.Int64("anonymised_users", affected))
	}
	return affected, nil
}


// RefreshExchangeRates fetches the latest USD->IDR exchange rate from an open FX feed and records it in exchange_rates.
func (j *JobRunner) RefreshExchangeRates(ctx context.Context) (decimal.Decimal, error) {
	reqCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, "https://open.er-api.com/v6/latest/USD", nil)
	if err != nil {
		return decimal.Zero, err
	}
	client := &http.Client{Timeout: 5 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return decimal.Zero, fmt.Errorf("failed fetching exchange rates: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return decimal.Zero, fmt.Errorf("exchange rate provider returned status %d", resp.StatusCode)
	}

	var body struct {
		Result string             `json:"result"`
		Rates  map[string]float64 `json:"rates"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		return decimal.Zero, fmt.Errorf("failed decoding exchange rate payload: %w", err)
	}
	idrFloat, ok := body.Rates["IDR"]
	if !ok || idrFloat < 1000 || idrFloat > 100000 {
		return decimal.Zero, fmt.Errorf("invalid IDR exchange rate received: %v", idrFloat)
	}

	rate := decimal.NewFromFloat(idrFloat).Round(6)
	id, _ := uuid.NewV7()
	_, err = j.store.CreateExchangeRate(ctx, store.CreateExchangeRateParams{
		ID:          id,
		BaseCode:    "USD",
		QuoteCode:   "IDR",
		Rate:        decimalutil.ToNumeric(rate),
		Source:      "open.er-api.com",
		EffectiveAt: pgtype.Timestamptz{Time: time.Now().UTC(), Valid: true},
	})
	if err != nil {
		return decimal.Zero, fmt.Errorf("failed persisting USD->IDR exchange rate: %w", err)
	}
	j.logger.Info("exchange rate USD->IDR refreshed", slog.String("rate", rate.StringFixed(2)))
	return rate, nil
}
