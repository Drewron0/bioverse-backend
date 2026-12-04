package payment_test

import (
	"context"
	"testing"
	"time"

	"github.com/Drewron0/bioverse-backend/internal/platform/payment"
	"github.com/shopspring/decimal"
)

func TestMockXenditClient(t *testing.T) {
	client := payment.NewXenditClient("", nil)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	inv, err := client.CreateInvoice(ctx, "test-ext-123", decimal.NewFromInt(51200), "Adoption donation", "budi@bioverse.test")
	if err != nil {
		t.Fatalf("expected nil error, got %v", err)
	}

	if inv.Status != "PENDING" {
		t.Errorf("expected PENDING status, got %s", inv.Status)
	}
	if inv.Amount != 51200 {
		t.Errorf("expected 51200 amount, got %d", inv.Amount)
	}
	if inv.QRISPayload == "" {
		t.Errorf("expected non-empty QRIS payload")
	}
}

func TestPlaceholderKeyUsesMockInvoice(t *testing.T) {
	c := payment.NewXenditClient("xnd_development_placeholder", nil)
	inv, err := c.CreateInvoice(context.Background(), "ext-1", decimal.NewFromInt(10000), "test", "")
	if err != nil {
		t.Fatalf("placeholder key should use the mock invoice, got error: %v", err)
	}
	if inv.QRISPayload == "" || inv.VANumber == "" {
		t.Fatalf("mock invoice must include QRIS and VA details, got %+v", inv)
	}
}
