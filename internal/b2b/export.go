package b2b

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"html"
	"strings"
	"time"
)

// ESGExportPayload aggregates all verified corporate ESG data for audit-ready PDF, CSV, and ZIP exports.
type ESGExportPayload struct {
	ReportID        string
	Title           string
	PeriodLabel     string
	CompanyName     string
	OJKTicker       string
	Framework       string
	BiodiversityStd string
	AssuranceGrade  string
	AuditorStatus   string
	GeneratedAt     time.Time
	FragmentsTotal  int32
	AnnualTarget    int32
	SurvivalRate    float64
	BenchmarkRate   float64
	SROIRatio       float64
	Pojk51Readiness float64
	Metrics         []BiodiversityMetricDTO
	Evidences       []MediaEvidenceDTO

	ReportingFrequency string
	TargetSROI         float64
	Frames             []SpiderFrameDTO
	Telemetry          *TelemetrySnapshotDTO
	// Photos holds JPEG bytes of evidence photos keyed by evidence ID. Only
	// photos that could be fetched are present; the PDF shows up to four.
	Photos map[string][]byte
}

// BuildMetricsCSV formats biodiversity metrics as a downloadable CSV dataset.
func BuildMetricsCSV(companyName string, metrics []BiodiversityMetricDTO) []byte {
	var buf bytes.Buffer
	buf.Write([]byte{0xEF, 0xBB, 0xBF}) // UTF-8 BOM for Excel compatibility
	w := csv.NewWriter(&buf)
	_ = w.Write([]string{"Company", "Fiscal Year", "Fiscal Quarter", "Indicator", "Unit", "Baseline", "Current", "Target", "Variance (%)", "Compliance Status"})
	for _, m := range metrics {
		_ = w.Write([]string{
			companyName,
			fmt.Sprintf("%d", m.FiscalYear),
			fmt.Sprintf("Q%d", m.FiscalQuarter),
			m.IndicatorName,
			m.Unit,
			m.BaselineValue,
			m.CurrentValue,
			m.TargetValue,
			m.VariancePercentage,
			m.Status,
		})
	}
	w.Flush()
	return buf.Bytes()
}

// BuildESGCSV produces a comprehensive ESG dataset CSV combining summary KPIs, biodiversity metrics, and photographic evidence.
func BuildESGCSV(p *ESGExportPayload) []byte {
	var buf bytes.Buffer
	buf.Write([]byte{0xEF, 0xBB, 0xBF})
	w := csv.NewWriter(&buf)
	_ = w.Write([]string{"Section", "Field / Indicator", "Value / Current", "Unit / Target", "Variance / Meta", "Status"})
	_ = w.Write([]string{"Summary", "Company", p.CompanyName, p.OJKTicker, p.Framework, p.AuditorStatus})
	_ = w.Write([]string{"Summary", "Reporting Period", p.PeriodLabel, p.BiodiversityStd, p.AssuranceGrade, p.GeneratedAt.UTC().Format(time.RFC3339)})
	_ = w.Write([]string{"KPI", "Coral Fragments Planted", fmt.Sprintf("%d", p.FragmentsTotal), fmt.Sprintf("Target %d", p.AnnualTarget), "", "ACTIVE"})
	_ = w.Write([]string{"KPI", "Baseline Survival Rate", fmt.Sprintf("%.2f%%", p.SurvivalRate), fmt.Sprintf(">= %.2f%%", p.BenchmarkRate), "", "VERIFIED"})
	_ = w.Write([]string{"KPI", "Social Return (SROI)", fmt.Sprintf("1 : %.2f", p.SROIRatio), "POJK 51 / GRI 101", fmt.Sprintf("Readiness %.2f%%", p.Pojk51Readiness), "COMPLIANT"})

	for _, m := range p.Metrics {
		_ = w.Write([]string{"Biodiversity Metric", m.IndicatorName, m.CurrentValue, fmt.Sprintf("%s (Baseline %s, Target %s)", m.Unit, m.BaselineValue, m.TargetValue), m.VariancePercentage + "%", strings.ToUpper(m.Status)})
	}
	for _, ev := range p.Evidences {
		_ = w.Write([]string{"Visual Evidence", fmt.Sprintf("Month %d: %s", ev.MilestoneMonth, ev.MilestoneTitle), ev.MediaURL, fmt.Sprintf("GPS %s, %s", ev.GPSLatitude, ev.GPSLongitude), fmt.Sprintf("Depth %sm | Captured %s", ev.DepthMeters, ev.CapturedAt), fmt.Sprintf("healthy=%v", ev.IsVerifiedHealthy)})
	}
	w.Flush()
	return buf.Bytes()
}

// BuildESGZIP packages the audit-ready PDF, CSV dataset, and cryptographic manifest into a ZIP archive.
func BuildESGZIP(p *ESGExportPayload) ([]byte, error) {
	pdfBytes := BuildESGPDF(p)
	csvBytes := BuildESGCSV(p)

	pdfSum := sha256.Sum256(pdfBytes)
	csvSum := sha256.Sum256(csvBytes)
	manifest, _ := json.MarshalIndent(map[string]any{
		"report_id":        p.ReportID,
		"title":            p.Title,
		"company_name":     p.CompanyName,
		"reporting_period": p.PeriodLabel,
		"generated_at":     p.GeneratedAt.UTC().Format(time.RFC3339),
		"files": map[string]string{
			"esg-audit-report.pdf":         hex.EncodeToString(pdfSum[:]),
			"esg-biodiversity-dataset.csv": hex.EncodeToString(csvSum[:]),
		},
	}, "", "  ")

	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	files := []struct {
		name string
		data []byte
	}{
		{"esg-audit-report.pdf", pdfBytes},
		{"esg-biodiversity-dataset.csv", csvBytes},
		{"audit-manifest.json", manifest},
	}
	for _, f := range files {
		fw, err := zw.Create(f.name)
		if err != nil {
			return nil, err
		}
		if _, err := fw.Write(f.data); err != nil {
			return nil, err
		}
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// BuildMediaArchiveZIP creates a downloadable ZIP archive of verified subsea evidence metadata, EXIF JSON, and telemetry logs.
func BuildMediaArchiveZIP(companyName string, frames []SpiderFrameDTO, telemetry *TelemetrySnapshotDTO, evidences []MediaEvidenceDTO) ([]byte, error) {
	var csvBuf bytes.Buffer
	cw := csv.NewWriter(&csvBuf)
	_ = cw.Write([]string{"Evidence ID", "Milestone Month", "Title", "Subtitle", "Media URL", "Raw Archive URL", "GPS Latitude", "GPS Longitude", "Depth (m)", "Verified Healthy", "Captured At"})
	for _, ev := range evidences {
		_ = cw.Write([]string{
			ev.ID, fmt.Sprintf("%d", ev.MilestoneMonth), ev.MilestoneTitle, ev.SubtitleMetrics,
			ev.MediaURL, ev.RawArchiveURL, ev.GPSLatitude, ev.GPSLongitude, ev.DepthMeters,
			fmt.Sprintf("%v", ev.IsVerifiedHealthy), ev.CapturedAt,
		})
	}
	cw.Flush()

	manifest, _ := json.MarshalIndent(map[string]any{
		"company_name":     companyName,
		"exported_at":      time.Now().UTC().Format(time.RFC3339),
		"active_frames":    frames,
		"latest_telemetry": telemetry,
		"evidence_records": evidences,
	}, "", "  ")

	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, f := range []struct {
		name string
		data []byte
	}{
		{"photographic-evidence-index.csv", csvBuf.Bytes()},
		{"exif-and-telemetry-manifest.json", manifest},
	} {
		fw, err := zw.Create(f.name)
		if err != nil {
			return nil, err
		}
		if _, err := fw.Write(f.data); err != nil {
			return nil, err
		}
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// BuildPRKitZIP generates a downloadable PR Media Kit ZIP including a custom seabed plaque SVG and ESG press summary.
func BuildPRKitZIP(companyName, ticker, plaqueText string, frames []SpiderFrameDTO, assets []PRAssetDTO) ([]byte, error) {
	if strings.TrimSpace(plaqueText) == "" {
		plaqueText = companyName
	}
	plaqueSVG := fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg" width="800" height="420" viewBox="0 0 800 420">
  <defs>
    <linearGradient id="sea" x1="0" y1="0" x2="0" y2="1">
      <stop offset="0%%" stop-color="#073445"/>
      <stop offset="100%%" stop-color="#0F5F6B"/>
    </linearGradient>
  </defs>
  <rect width="800" height="420" rx="20" fill="url(#sea)"/>
  <rect x="70" y="90" width="660" height="240" rx="16" fill="#174E5A" stroke="#36B5AC" stroke-width="3"/>
  <text x="400" y="165" text-anchor="middle" fill="#A6EFE8" font-family="Arial, sans-serif" font-size="18" font-weight="bold" letter-spacing="3">BIOVERSE SUBSEA SPONSORSHIP PLAQUE</text>
  <text x="400" y="220" text-anchor="middle" fill="#FFFFFF" font-family="Arial, sans-serif" font-size="30" font-weight="bold">%s</text>
  <text x="400" y="268" text-anchor="middle" fill="#CFE9EC" font-family="Arial, sans-serif" font-size="16">%s • GPS VERIFIED CORAL RESTORATION</text>
</svg>`, html.EscapeString(plaqueText), html.EscapeString(nonEmpty(ticker, "CORPORATE PARTNER")))

	summary := fmt.Sprintf("# %s — BioVerse PR Media Kit\n\n- **Plaque Inscription:** %s\n- **Assigned Spider Frames:** %d\n- **Generated At:** %s\n",
		companyName, plaqueText, len(frames), time.Now().UTC().Format(time.RFC3339))

	manifest, _ := json.MarshalIndent(map[string]any{
		"company_name":       companyName,
		"plaque_inscription": plaqueText,
		"frames":             frames,
		"registered_assets":  assets,
	}, "", "  ")

	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, f := range []struct {
		name string
		data []byte
	}{
		{"seabed-logo-plaque.svg", []byte(plaqueSVG)},
		{"pr-media-summary.md", []byte(summary)},
		{"assets-manifest.json", manifest},
	} {
		fw, err := zw.Create(f.name)
		if err != nil {
			return nil, err
		}
		if _, err := fw.Write(f.data); err != nil {
			return nil, err
		}
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func nonEmpty(v, fallback string) string {
	if strings.TrimSpace(v) != "" {
		return v
	}
	return fallback
}
