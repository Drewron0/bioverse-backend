package b2b

import (
	"testing"

	"github.com/shopspring/decimal"
)

func TestComputeSROI(t *testing.T) {
	res := ComputeSROI(SROIInput{
		TotalInvestmentUSD:     decimal.NewFromFloat(5000.00),
		TargetSROIRatio:        decimal.NewFromFloat(5.00),
		SurvivalRatePct:        decimal.NewFromFloat(85.00),
		FramesFragmentsPlanted: 150,
		UsedSponsoredQuota:     50,
		ActiveFramesCount:      10,
	})

	if res.TotalUnitsTracked != 200 {
		t.Errorf("expected 200 total units, got %d", res.TotalUnitsTracked)
	}
	// Ecosystem: 200 * 0.85 * 145 = 24650.00
	if res.EstimatedEcosystemValueUSD != "24650.00" {
		t.Errorf("expected ecosystem value 24650.00, got %s", res.EstimatedEcosystemValueUSD)
	}
	// Social: 10*180 + 200*28 = 1800 + 5600 = 7400.00
	if res.EstimatedSocialValueUSD != "7400.00" {
		t.Errorf("expected social value 7400.00, got %s", res.EstimatedSocialValueUSD)
	}
	// Total impact: 32050.00 / 5000 = 6.41
	if res.SROIRatio != 6.41 {
		t.Errorf("expected SROI ratio 6.41, got %v", res.SROIRatio)
	}
	if res.TargetAttainmentPct != 128.2 {
		t.Errorf("expected target attainment 128.2%%, got %v", res.TargetAttainmentPct)
	}
	if res.LocalJobsSupported != 9 {
		t.Errorf("expected 9 local jobs supported, got %d", res.LocalJobsSupported)
	}
}

func TestComputeSROI_ZeroInvestmentSafe(t *testing.T) {
	res := ComputeSROI(SROIInput{
		TotalInvestmentUSD: decimal.Zero,
	})
	if res.SROIRatio != 0 {
		t.Errorf("expected 0 SROI when investment is 0, got %v", res.SROIRatio)
	}
	if res.TargetSROIRatio != 5.0 {
		t.Errorf("expected default target SROI 5.0, got %v", res.TargetSROIRatio)
	}
}
