package catalog_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Drewron0/bioverse-backend/internal/catalog"
	"github.com/Drewron0/bioverse-backend/internal/platform/config"
	"github.com/Drewron0/bioverse-backend/internal/platform/database"
	"github.com/Drewron0/bioverse-backend/internal/platform/store"
	"github.com/shopspring/decimal"
)

func TestLatestExchangeRate(t *testing.T) {
	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("load config: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	pool, err := database.NewPool(ctx, cfg.Database)
	if err != nil {
		t.Fatalf("connect db: %v", err)
	}
	defer pool.Close()
	svc := catalog.NewService(pool, store.New(pool), false)

	rate, err := svc.LatestExchangeRate(ctx, "USD", "IDR")
	if err != nil {
		t.Fatalf("seeded USD→IDR rate: %v", err)
	}
	if d, err := decimal.NewFromString(rate.Rate); err != nil || !d.IsPositive() {
		t.Errorf("rate %q is not a positive number", rate.Rate)
	}

	if _, err := svc.LatestExchangeRate(ctx, "XXX", "YYY"); !errors.Is(err, catalog.ErrExchangeRateNotFound) {
		t.Errorf("unknown pair: want ErrExchangeRateNotFound, got %v", err)
	}
}
