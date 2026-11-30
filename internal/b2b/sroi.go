package b2b

import (
	"context"
	"fmt"
	"strings"

	"github.com/Drewron0/bioverse-backend/internal/platform/decimalutil"
	"github.com/google/uuid"
	"github.com/shopspring/decimal"
)

// Valuation constants for Ridge-to-Reef SROI modeling (USD per unit).
var (
	ecosystemValuePerSurvivingUnitUSD = decimal.NewFromFloat(145.00)
	socialValuePerActiveFrameUSD      = decimal.NewFromFloat(180.00)
	socialValuePerRestoredUnitUSD     = decimal.NewFromFloat(28.00)
	co2OffsetKgPerSurvivingUnit       = decimal.NewFromFloat(22.50)
)

// SROIMetricsDTO captures Social Return on Investment and ecological impact KPIs for a B2B partner.
type SROIMetricsDTO struct {
	TotalInvestmentUSD         string  `json:"total_investment_usd"`
	EstimatedEcosystemValueUSD string  `json:"estimated_ecosystem_value_usd"`
	EstimatedSocialValueUSD    string  `json:"estimated_social_value_usd"`
	TotalImpactValueUSD        string  `json:"total_impact_value_usd"`
	SROIRatio                  float64 `json:"sroi_ratio"`
	TargetSROIRatio            float64 `json:"target_sroi_ratio"`
	TargetAttainmentPct        float64 `json:"target_attainment_pct"`
	EstimatedCO2OffsetKg       float64 `json:"estimated_co2_offset_kg"`
	LocalJobsSupported         int32   `json:"local_jobs_supported"`
	TotalUnitsTracked          int32   `json:"total_units_tracked"`
	ActiveFramesCount          int32   `json:"active_frames_count"`
	SurvivalRatePct            float64 `json:"survival_rate_pct"`
}

// SROIInput holds numeric inputs for deterministic SROI computation.
type SROIInput struct {
	TotalInvestmentUSD        decimal.Decimal
	TargetSROIRatio           decimal.Decimal
	SurvivalRatePct           decimal.Decimal
	FramesFragmentsPlanted    int32
	UsedSponsoredQuota        int32
	ActiveFramesCount         int32
}

// ComputeSROI computes SROI ratio, ecosystem/social valuation, CO2 offset, and local jobs from restoration inputs.
func ComputeSROI(in SROIInput) SROIMetricsDTO {
	targetRatio := in.TargetSROIRatio
	if targetRatio.LessThanOrEqual(decimal.Zero) {
		targetRatio = decimal.NewFromFloat(5.00)
	}

	survivalPct := in.SurvivalRatePct
	if survivalPct.LessThanOrEqual(decimal.Zero) {
		survivalPct = decimal.NewFromFloat(66.67)
	}
	if survivalPct.GreaterThan(decimal.NewFromInt(100)) {
		survivalPct = decimal.NewFromInt(100)
	}
	survivalFactor := survivalPct.Div(decimal.NewFromInt(100))

	totalUnits := in.FramesFragmentsPlanted + in.UsedSponsoredQuota
	unitsDec := decimal.NewFromInt(int64(totalUnits))
	framesDec := decimal.NewFromInt(int64(in.ActiveFramesCount))

	survivingUnits := unitsDec.Mul(survivalFactor)
	ecosystemVal := survivingUnits.Mul(ecosystemValuePerSurvivingUnitUSD).Round(2)
	socialVal := framesDec.Mul(socialValuePerActiveFrameUSD).Add(unitsDec.Mul(socialValuePerRestoredUnitUSD)).Round(2)
	totalImpact := ecosystemVal.Add(socialVal).Round(2)

	sroiRatio := decimal.Zero
	if in.TotalInvestmentUSD.GreaterThan(decimal.Zero) {
		sroiRatio = totalImpact.Div(in.TotalInvestmentUSD).Round(2)
	}

	attainmentPct := decimal.Zero
	if targetRatio.GreaterThan(decimal.Zero) {
		attainmentPct = sroiRatio.Div(targetRatio).Mul(decimal.NewFromInt(100)).Round(2)
	}

	co2Offset := survivingUnits.Mul(co2OffsetKgPerSurvivingUnit).Round(2)

	var jobs int32
	if totalUnits > 0 || in.ActiveFramesCount > 0 {
		jobs = in.ActiveFramesCount/2 + totalUnits/50
		if jobs < 1 {
			jobs = 1
		}
	}

	sroiFloat, _ := sroiRatio.Float64()
	targetFloat, _ := targetRatio.Float64()
	attainmentFloat, _ := attainmentPct.Float64()
	co2Float, _ := co2Offset.Float64()
	survivalFloat, _ := survivalPct.Round(2).Float64()

	return SROIMetricsDTO{
		TotalInvestmentUSD:         in.TotalInvestmentUSD.Round(2).StringFixed(2),
		EstimatedEcosystemValueUSD: ecosystemVal.StringFixed(2),
		EstimatedSocialValueUSD:    socialVal.StringFixed(2),
		TotalImpactValueUSD:        totalImpact.StringFixed(2),
		SROIRatio:                  sroiFloat,
		TargetSROIRatio:            targetFloat,
		TargetAttainmentPct:        attainmentFloat,
		EstimatedCO2OffsetKg:       co2Float,
		LocalJobsSupported:         jobs,
		TotalUnitsTracked:          totalUnits,
		ActiveFramesCount:          in.ActiveFramesCount,
		SurvivalRatePct:            survivalFloat,
	}
}

// CalculateSROI fetches company contract, frame, quota, and survival metric data to calculate live SROI.
func (s *Service) CalculateSROI(ctx context.Context, companyID uuid.UUID) (*SROIMetricsDTO, error) {
	agg, err := s.store.GetCompanySROIAggregates(ctx, companyID)
	if err != nil {
		return nil, fmt.Errorf("failed to fetch SROI aggregates: %w", err)
	}

	survivalPct := decimalutil.FromNumeric(agg.BaselineSurvivalBenchmark)
	// Prefer latest recorded survival rate biodiversity metric if available.
	if metrics, err := s.store.ListAllESGMetricsByCompany(ctx, companyID); err == nil {
		for _, m := range metrics {
			if strings.Contains(strings.ToLower(m.IndicatorName), "survival") {
				val := decimalutil.FromNumeric(m.CurrentValue)
				if val.GreaterThan(decimal.Zero) {
					survivalPct = val
					break
				}
			}
		}
	}

	dto := ComputeSROI(SROIInput{
		TotalInvestmentUSD:     decimalutil.FromNumeric(agg.TotalInvestmentUsd),
		TargetSROIRatio:        decimalutil.FromNumeric(agg.TargetSroiRatio),
		SurvivalRatePct:        survivalPct,
		FramesFragmentsPlanted: agg.FramesFragmentsPlanted,
		UsedSponsoredQuota:     agg.UsedSponsoredQuota,
		ActiveFramesCount:      agg.ActiveFramesCount,
	})
	return &dto, nil
}
