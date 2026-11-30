package b2b

import (
	"archive/zip"
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/Drewron0/bioverse-backend/internal/platform/decimalutil"
	"github.com/Drewron0/bioverse-backend/internal/platform/store"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/shopspring/decimal"
)

func TestGenerateESGExports_PDF_CSV_ZIP(t *testing.T) {
	compID, _ := uuid.NewV7()
	repID, _ := uuid.NewV7()
	metricID, _ := uuid.NewV7()

	sroi := ComputeSROI(SROIInput{
		TotalInvestmentUSD:     decimal.NewFromFloat(5000),
		TargetSROIRatio:        decimal.NewFromFloat(5.0),
		SurvivalRatePct:        decimal.NewFromFloat(85.5),
		FramesFragmentsPlanted: 120,
		UsedSponsoredQuota:     30,
		ActiveFramesCount:      8,
	})

	bundle := ESGReportBundle{
		Company: store.Companies{
			ID:                   compID,
			LegalName:            "PT Samudera Lestari Tbk",
			IdxOjkTicker:         pgtype.Text{String: "SMDR", Valid: true},
			MandatoryFramework:   "POJK_51_2017",
			BiodiversityStandard: "GRI_101",
		},
		Report: store.EsgAuditReports{
			ID:                   repID,
			CompanyID:            compID,
			Title:                "Q4 2026 Sustainability Assurance Report",
			FiscalYear:           2026,
			FiscalQuarter:        4,
			ReportingPeriodLabel: "Q4 2026",
			Pojk51ReadinessPct:   decimalutil.ToNumeric(decimal.NewFromFloat(92.5)),
			GriCriteriaMet:       12,
			AssuranceGrade:       "Grade_A",
			AuditorStatus:        store.ReportAuditStatusCertified,
		},
		Dashboard: &CorporateDashboardDTO{
			CompanyID:            compID.String(),
			LegalName:            "PT Samudera Lestari Tbk",
			AnnualFragmentTarget: 200,
			TotalSponsoredQuota:  150,
			UsedSponsoredQuota:   120,
			RemainingQuota:       30,
			Pojk51ReadinessPct:   60.0,
			SROI:                 &sroi,
		},
		SROI: &sroi,
		Metrics: []store.EsgBiodiversityMetrics{
			{
				ID:                 metricID,
				CompanyID:          compID,
				FiscalYear:         2026,
				FiscalQuarter:      4,
				IndicatorName:      "Coral Survival Rate",
				Unit:               "%",
				BaselineValue:      decimalutil.ToNumeric(decimal.NewFromFloat(66.67)),
				CurrentValue:       decimalutil.ToNumeric(decimal.NewFromFloat(85.50)),
				TargetValue:        decimalutil.ToNumeric(decimal.NewFromFloat(80.00)),
				VariancePercentage: decimalutil.ToNumeric(decimal.NewFromFloat(28.24)),
				Status:             store.ComplianceStatusCompliant,
				CreatedAt:          pgtype.Timestamptz{Time: time.Now().UTC(), Valid: true},
			},
		},
	}

	// 1. Verify CSV
	csvBytes, err := GenerateMetricsCSV(bundle.Metrics)
	if err != nil {
		t.Fatalf("GenerateMetricsCSV failed: %v", err)
	}
	csvStr := string(csvBytes)
	if !strings.Contains(csvStr, "Coral Survival Rate") || !strings.Contains(csvStr, "85.50") {
		t.Errorf("CSV missing expected metric content: %s", csvStr)
	}

	// 2. Verify PDF
	pdfBytes, err := GenerateESGAuditPDF(bundle)
	if err != nil {
		t.Fatalf("GenerateESGAuditPDF failed: %v", err)
	}
	if !bytes.HasPrefix(pdfBytes, []byte("%PDF-1.4\n")) {
		t.Errorf("PDF missing %%PDF-1.4 header")
	}
	if !bytes.Contains(pdfBytes, []byte("%%EOF")) {
		t.Errorf("PDF missing %%%%EOF trailer")
	}
	if !bytes.Contains(pdfBytes, []byte("PT Samudera Lestari Tbk")) {
		t.Errorf("PDF missing company name")
	}

	// 3. Verify ZIP
	zipBytes, err := GenerateESGAuditZIP(bundle)
	if err != nil {
		t.Fatalf("GenerateESGAuditZIP failed: %v", err)
	}
	zr, err := zip.NewReader(bytes.NewReader(zipBytes), int64(len(zipBytes)))
	if err != nil {
		t.Fatalf("invalid ZIP archive: %v", err)
	}
	seen := map[string]bool{}
	for _, f := range zr.File {
		seen[f.Name] = true
	}
	for _, expected := range []string{"esg_audit_report.pdf", "esg_biodiversity_metrics.csv", "sroi_summary.json", "visual_proof_manifest.json"} {
		if !seen[expected] {
			t.Errorf("ZIP missing expected entry %s", expected)
		}
	}
}
