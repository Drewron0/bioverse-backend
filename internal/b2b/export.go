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
}

// BuildESGPDF renders a valid, self-contained %PDF-1.4 ESG compliance audit document.
func BuildESGPDF(p *ESGExportPayload) []byte {
	lines := []string{
		"BIOVERSE B2B ESG COMPLIANCE AUDIT REPORT",
		fmt.Sprintf("Report Title: %s", safePDFText(p.Title)),
		fmt.Sprintf("Corporate Partner: %s (%s)", safePDFText(p.CompanyName), safePDFText(nonEmpty(p.OJKTicker, "N/A"))),
		fmt.Sprintf("Reporting Period: %s | Framework: %s | Standard: %s", safePDFText(p.PeriodLabel), safePDFText(p.Framework), safePDFText(p.BiodiversityStd)),
		fmt.Sprintf("Assurance Grade: %s | Auditor Status: %s | Generated: %s", safePDFText(p.AssuranceGrade), safePDFText(p.AuditorStatus), p.GeneratedAt.UTC().Format("2006-01-02 15:04 UTC")),
		"------------------------------------------------------------------------",
		"1. EXECUTIVE IMPACT SUMMARY",
		fmt.Sprintf("   Total Coral Fragments Planted : %d / %d annual target", p.FragmentsTotal, p.AnnualTarget),
		fmt.Sprintf("   Baseline Survival Rate        : %.2f%% (Benchmark: >= %.2f%%)", p.SurvivalRate, p.BenchmarkRate),
		fmt.Sprintf("   Social Return (SROI)          : 1 : %.2f", p.SROIRatio),
		fmt.Sprintf("   POJK 51 Readiness             : %.2f%%", p.Pojk51Readiness),
		"------------------------------------------------------------------------",
		"2. OJK-READY BIODIVERSITY METRICS (POJK 51 / GRI 101 & 304)",
	}

	if len(p.Metrics) == 0 {
		lines = append(lines, "   No biodiversity metrics recorded for this fiscal period yet.")
	} else {
		for _, m := range p.Metrics {
			lines = append(lines, fmt.Sprintf("   - %s: Baseline %s %s | Current %s %s | Target %s %s | Var %s%% [%s]",
				safePDFText(m.IndicatorName),
				safePDFText(m.BaselineValue), safePDFText(m.Unit),
				safePDFText(m.CurrentValue), safePDFText(m.Unit),
				safePDFText(m.TargetValue), safePDFText(m.Unit),
				safePDFText(m.VariancePercentage),
				strings.ToUpper(safePDFText(m.Status)),
			))
		}
	}

	lines = append(lines,
		"------------------------------------------------------------------------",
		"3. VERIFIED SUBSEA PHOTOGRAPHIC EVIDENCE",
	)
	if len(p.Evidences) == 0 {
		lines = append(lines, "   No photographic milestones attached yet.")
	} else {
		for i, ev := range p.Evidences {
			if i >= 10 {
				lines = append(lines, fmt.Sprintf("   ... and %d additional verified records in CSV/ZIP annex.", len(p.Evidences)-10))
				break
			}
			lines = append(lines, fmt.Sprintf("   - Month %d | %s | GPS: %s, %s | Depth: %sm | Healthy: %v",
				ev.MilestoneMonth,
				safePDFText(ev.MilestoneTitle),
				safePDFText(ev.GPSLatitude),
				safePDFText(ev.GPSLongitude),
				safePDFText(ev.DepthMeters),
				ev.IsVerifiedHealthy,
			))
		}
	}

	var stream bytes.Buffer
	stream.WriteString("BT\n")
	y := 756
	for idx, line := range lines {
		if y < 48 {
			break
		}
		if idx == 0 {
			stream.WriteString(fmt.Sprintf("/F2 14 Tf 48 %d Td (%s) Tj\n", y, escapePDF(line)))
			y -= 24
			continue
		}
		if strings.HasPrefix(line, "1.") || strings.HasPrefix(line, "2.") || strings.HasPrefix(line, "3.") {
			stream.WriteString(fmt.Sprintf("/F2 11 Tf 1 0 0 1 48 %d Tm (%s) Tj\n", y, escapePDF(line)))
			y -= 16
			continue
		}
		stream.WriteString(fmt.Sprintf("/F1 9.5 Tf 1 0 0 1 48 %d Tm (%s) Tj\n", y, escapePDF(line)))
		y -= 14
	}
	stream.WriteString("ET\n")

	contentBytes := stream.Bytes()
	var pdf bytes.Buffer
	pdf.WriteString("%PDF-1.4\n")

	offsets := make([]int, 0, 6)
	writeObj := func(num int, body string) {
		offsets = append(offsets, pdf.Len())
		pdf.WriteString(fmt.Sprintf("%d 0 obj\n%s\nendobj\n", num, body))
	}

	writeObj(1, "<< /Type /Catalog /Pages 2 0 R >>")
	writeObj(2, "<< /Type /Pages /Kids [3 0 R] /Count 1 >>")
	writeObj(3, "<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Resources << /Font << /F1 4 0 R /F2 5 0 R >> >> /Contents 6 0 R >>")
	writeObj(4, "<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>")
	writeObj(5, "<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica-Bold >>")
	writeObj(6, fmt.Sprintf("<< /Length %d >>\nstream\n%sendstream", len(contentBytes), contentBytes))

	xrefStart := pdf.Len()
	pdf.WriteString(fmt.Sprintf("xref\n0 %d\n", len(offsets)+1))
	pdf.WriteString("0000000000 65535 f \n")
	for _, off := range offsets {
		pdf.WriteString(fmt.Sprintf("%010d 00000 n \n", off))
	}
	pdf.WriteString(fmt.Sprintf("trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(offsets)+1, xrefStart))
	return pdf.Bytes()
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
			"esg-audit-report.pdf":        hex.EncodeToString(pdfSum[:]),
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
		"company_name":       companyName,
		"exported_at":        time.Now().UTC().Format(time.RFC3339),
		"active_frames":      frames,
		"latest_telemetry":   telemetry,
		"evidence_records":   evidences,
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

func safePDFText(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r >= 32 && r <= 126 {
			b.WriteRune(r)
		} else if r == '\n' || r == '\r' || r == '\t' {
			b.WriteByte(' ')
		} else {
			b.WriteByte('?')
		}
	}
	return b.String()
}

func escapePDF(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, "(", `\(`)
	s = strings.ReplaceAll(s, ")", `\)`)
	return s
}

func nonEmpty(v, fallback string) string {
	if strings.TrimSpace(v) != "" {
		return v
	}
	return fallback
}
