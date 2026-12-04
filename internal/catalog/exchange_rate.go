package catalog

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/Drewron0/bioverse-backend/internal/platform/decimalutil"
	"github.com/Drewron0/bioverse-backend/internal/platform/httperr"
	"github.com/Drewron0/bioverse-backend/internal/platform/store"
)

// ErrExchangeRateNotFound means no rate is stored for the currency pair.
var ErrExchangeRateNotFound = errors.New("exchange rate not found")

// ExchangeRateDTO is the latest stored rate for one currency pair, so clients
// can show prices (stored in USD) in the user's currency before checkout.
type ExchangeRateDTO struct {
	BaseCode    string    `json:"base_code"`
	QuoteCode   string    `json:"quote_code"`
	Rate        string    `json:"rate"`
	EffectiveAt time.Time `json:"effective_at"`
}

// LatestExchangeRate returns the newest rate for base→quote.
func (s *Service) LatestExchangeRate(ctx context.Context, base, quote string) (*ExchangeRateDTO, error) {
	rec, err := s.store.GetLatestExchangeRate(ctx, store.GetLatestExchangeRateParams{BaseCode: base, QuoteCode: quote})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrExchangeRateNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("get exchange rate: %w", err)
	}
	return &ExchangeRateDTO{
		BaseCode:    rec.BaseCode,
		QuoteCode:   rec.QuoteCode,
		Rate:        decimalutil.FromNumeric(rec.Rate).StringFixed(6),
		EffectiveAt: rec.EffectiveAt.Time,
	}, nil
}

func (h *Handler) handleExchangeRate(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	base := strings.ToUpper(strings.TrimSpace(q.Get("base")))
	quote := strings.ToUpper(strings.TrimSpace(q.Get("quote")))
	if base == "" {
		base = "USD"
	}
	if quote == "" {
		quote = "IDR"
	}
	if len(base) != 3 || len(quote) != 3 {
		httperr.BadRequest(w, r, "base and quote must be 3-letter currency codes", nil)
		return
	}

	rate, err := h.service.LatestExchangeRate(r.Context(), base, quote)
	if errors.Is(err, ErrExchangeRateNotFound) {
		httperr.NotFound(w, r, fmt.Sprintf("No exchange rate for %s to %s", base, quote))
		return
	}
	if err != nil {
		httperr.InternalServerError(w, r)
		return
	}
	writeJSON(w, http.StatusOK, rate)
}
