package b2b

import (
	"archive/zip"
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/Drewron0/bioverse-backend/internal/platform/store"
	"github.com/shopspring/decimal"
)

func TestCalculateSROIAndRBAC(t *testing.T) {
	ratio := CalculateSROI(12450, 84.20, decimal.NewFromInt(41200), decimal.NewFromFloat(5.0))
	if ratio < 4.0 || ratio > 4.2 {
		t.Fatalf("expected SROI around 4.13, got %.2f", ratio)
	}

	fallback := CalculateSROI(0, 0, decimal.Zero, decimal.NewFromFloat(4.50))
	if fallback != 4.50 {
		t.Fatalf("expected fallback target SROI 4.50, got %.2f", fallback)
	}

	if !CanWrite(store.B2bPermissionAdmin) || !CanWrite(store.B2bPermissionSignOff) || !CanWrite(store.B2bPermissionEdit) {
		t.Fatal("expected edit/sign_off/admin to have write permissions")
	}
	if CanWrite(store.B2bPermissionViewOnly) {
		t.Fatal("view_only must not have write permission")
	}
	if !CanAdmin(store.B2bPermissionAdmin) || CanAdmin(store.B2bPermissionEdit) {
		t.Fatal("CanAdmin mismatch")
	}
}

func TestESGExportsPDFCSVZIPAndPRKit(t *testing.T) {
	payload := &ESGExportPayload{
		ReportID:        "rep-12345678",
		Title:           "Q3 2026 ESG Biodiversity Compliance Audit",
		PeriodLabel:     "Q3 2026",
		CompanyName:     "PT Samudera Nusantara Tbk",
		OJKTicker:       "SMDR",
		Framework:       "POJK_51_2017",
		BiodiversityStd: "GRI_101",
		AssuranceGrade:  "Grade_A",
		AuditorStatus:   "certified",
		GeneratedAt:     time.Date(2026, 11, 28, 10, 0, 0, 0, time.UTC),
		FragmentsTotal:  12450,
		AnnualTarget:    10000,
		SurvivalRate:    84.20,
		BenchmarkRate:   66.67,
		SROIRatio:       4.12,
		Pojk51Readiness: 100.0,
		Metrics: []BiodiversityMetricDTO{
			{
				FiscalYear:         2026,
				FiscalQuarter:      3,
				IndicatorName:      "Hard Coral Cover Percentage",
				Unit:               "%",
				BaselineValue:      "14.20",
				CurrentValue:       "38.60",
				TargetValue:        "30.00",
				VariancePercentage: "24.40",
				Status:             "compliant",
			},
		},
		Evidences: []MediaEvidenceDTO{
			{
				ID:                "ev-1",
				MilestoneMonth:    1,
				MilestoneTitle:    "Initial Growth",
				SubtitleMetrics:   "Akaso 4K",
				MediaURL:          "https://example.com/m1.jpg",
				GPSLatitude:       "-8.1234",
				GPSLongitude:      "114.4321",
				DepthMeters:       "6.2",
				IsVerifiedHealthy: true,
				CapturedAt:        "2026-08-18T10:00:00Z",
			},
		},
	}

	pdfBytes := BuildESGPDF(payload)
	if !bytes.HasPrefix(pdfBytes, []byte("%PDF-1.4")) || !bytes.Contains(pdfBytes, []byte("PT Samudera Nusantara Tbk")) {
		t.Fatal("generated PDF is missing valid header or company name")
	}
	if !bytes.Contains(pdfBytes, []byte("/Filter /FlateDecode")) || bytes.Count(pdfBytes, []byte("/Type /Page ")) < 1 {
		t.Fatal("generated PDF has no compressed page content")
	}
	if got := executiveSummaryText(payload); !strings.Contains(got, "12,450 coral fragments") || !strings.Contains(got, "1 of 1 biodiversity indicators are compliant") {
		t.Fatalf("executive summary missing key figures: %s", got)
	}

	csvBytes := BuildESGCSV(payload)
	if !strings.Contains(string(csvBytes), "Hard Coral Cover Percentage") || !strings.Contains(string(csvBytes), "1 : 4.12") {
		t.Fatal("generated CSV missing expected metrics or SROI")
	}

	zipBytes, err := BuildESGZIP(payload)
	if err != nil {
		t.Fatalf("BuildESGZIP failed: %v", err)
	}
	zr, err := zip.NewReader(bytes.NewReader(zipBytes), int64(len(zipBytes)))
	if err != nil {
		t.Fatalf("invalid ESG zip archive: %v", err)
	}
	if len(zr.File) != 3 {
		t.Fatalf("expected 3 files in ESG zip, got %d", len(zr.File))
	}

	prZip, err := BuildPRKitZIP("PT Samudera Nusantara Tbk", "SMDR", "SAMUDERA LESTARI", nil, nil)
	if err != nil {
		t.Fatalf("BuildPRKitZIP failed: %v", err)
	}
	prReader, err := zip.NewReader(bytes.NewReader(prZip), int64(len(prZip)))
	if err != nil || len(prReader.File) != 3 {
		t.Fatalf("invalid PR kit zip: %v", err)
	}
}
