package b2b

import (
	"archive/zip"
	"bytes"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/Drewron0/bioverse-backend/internal/platform/decimalutil"
	"github.com/Drewron0/bioverse-backend/internal/platform/store"
)

// ESGReportBundle aggregates all corporate ESG, SROI, visual proof, and telemetry data for export.
type ESGReportBundle struct {
	Company   store.Companies
	Report    store.EsgAuditReports
	Dashboard *CorporateDashboardDTO
	SROI      *SROIMetricsDTO
	Metrics   []store.EsgBiodiversityMetrics
	Evidences []store.MediaEvidences
	Telemetry []store.SubseaTelemetryLogs
}

// GenerateMetricsCSV serializes ESG biodiversity metrics into RFC 4180 CSV bytes.
func GenerateMetricsCSV(metrics []store.EsgBiodiversityMetrics) ([]byte, error) {
	var buf bytes.Buffer
	w := csv.NewWriter(&buf)

	header := []string{
		"id", "fiscal_year", "fiscal_quarter", "indicator_name", "unit",
		"baseline_value", "current_value", "target_value", "variance_percentage",
		"status", "created_at",
	}
	if err := w.Write(header); err != nil {
		return nil, err
	}

	for _, m := range metrics {
		row := []string{
			m.ID.String(),
			fmt.Sprintf("%d", m.FiscalYear),
			fmt.Sprintf("%d", m.FiscalQuarter),
			m.IndicatorName,
			m.Unit,
			decimalutil.FromNumeric(m.BaselineValue).StringFixed(2),
			decimalutil.FromNumeric(m.CurrentValue).StringFixed(2),
			decimalutil.FromNumeric(m.TargetValue).StringFixed(2),
			decimalutil.FromNumeric(m.VariancePercentage).StringFixed(2),
			string(m.Status),
			m.CreatedAt.Time.UTC().Format(time.RFC3339),
		}
		if err := w.Write(row); err != nil {
			return nil, err
		}
	}

	w.Flush()
	if err := w.Error(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// GenerateESGAuditPDF builds a standards-compliant PDF 1.4 ESG & Biodiversity Audit Report.
func GenerateESGAuditPDF(bundle ESGReportBundle) ([]byte, error) {
	lines := make([]string, 0, 64)
	lines = append(lines,
		"BIOVERSE ESG & BIODIVERSITY AUDIT REPORT",
		"================================================================",
		fmt.Sprintf("Report Title        : %s", safePDFText(bundle.Report.Title)),
		fmt.Sprintf("Reporting Period    : %s (FY%d Q%d)", safePDFText(bundle.Report.ReportingPeriodLabel), bundle.Report.FiscalYear, bundle.Report.FiscalQuarter),
		fmt.Sprintf("Company Legal Name  : %s", safePDFText(bundle.Company.LegalName)),
		fmt.Sprintf("IDX / OJK Ticker    : %s", safePDFText(defaultStr(bundle.Company.IdxOjkTicker.String, "N/A"))),
		fmt.Sprintf("Mandatory Framework : %s | Standard: %s", safePDFText(bundle.Company.MandatoryFramework), safePDFText(bundle.Company.BiodiversityStandard)),
		fmt.Sprintf("Assurance Grade     : %s | Auditor Status: %s", safePDFText(bundle.Report.AssuranceGrade), safePDFText(string(bundle.Report.AuditorStatus))),
		fmt.Sprintf("POJK 51 Readiness   : %s%% | GRI Criteria Met: %d", decimalutil.FromNumeric(bundle.Report.Pojk51ReadinessPct).StringFixed(2), bundle.Report.GriCriteriaMet),
		fmt.Sprintf("Generated At (UTC)  : %s", time.Now().UTC().Format(time.RFC3339)),
		"",
		"1. EXECUTIVE IMPACT & SROI SUMMARY",
		"----------------------------------------------------------------",
	)

	if bundle.Dashboard != nil {
		lines = append(lines,
			fmt.Sprintf("Annual Fragment Target : %d units", bundle.Dashboard.AnnualFragmentTarget),
			fmt.Sprintf("Sponsored Quota Used   : %d / %d (Remaining: %d)", bundle.Dashboard.UsedSponsoredQuota, bundle.Dashboard.TotalSponsoredQuota, bundle.Dashboard.RemainingQuota),
		)
	}
	if bundle.SROI != nil {
		lines = append(lines,
			fmt.Sprintf("Total Investment (USD) : $%s", bundle.SROI.TotalInvestmentUSD),
			fmt.Sprintf("Ecosystem Value (USD)  : $%s", bundle.SROI.EstimatedEcosystemValueUSD),
			fmt.Sprintf("Social Value (USD)     : $%s", bundle.SROI.EstimatedSocialValueUSD),
			fmt.Sprintf("Total Impact (USD)     : $%s", bundle.SROI.TotalImpactValueUSD),
			fmt.Sprintf("SROI Ratio             : %.2fx (Target: %.2fx | Attainment: %.2f%%)", bundle.SROI.SROIRatio, bundle.SROI.TargetSROIRatio, bundle.SROI.TargetAttainmentPct),
			fmt.Sprintf("Survival Rate          : %.2f%% | Active Frames: %d | Units: %d", bundle.SROI.SurvivalRatePct, bundle.SROI.ActiveFramesCount, bundle.SROI.TotalUnitsTracked),
			fmt.Sprintf("Estimated CO2 Offset   : %.2f kg | Local Jobs Supported: %d", bundle.SROI.EstimatedCO2OffsetKg, bundle.SROI.LocalJobsSupported),
		)
	}

	lines = append(lines,
		"",
		"2. BIODIVERSITY & COMPLIANCE METRICS (POJK 51 / GRI 101)",
		"----------------------------------------------------------------",
	)
	if len(bundle.Metrics) == 0 {
		lines = append(lines, "No biodiversity metrics recorded for this period.")
	} else {
		for _, m := range bundle.Metrics {
			lines = append(lines, fmt.Sprintf(
				"[FY%d Q%d] %s (%s): Base=%s Curr=%s Target=%s Var=%s%% [%s]",
				m.FiscalYear, m.FiscalQuarter,
				safePDFText(m.IndicatorName), safePDFText(m.Unit),
				decimalutil.FromNumeric(m.BaselineValue).StringFixed(2),
				decimalutil.FromNumeric(m.CurrentValue).StringFixed(2),
				decimalutil.FromNumeric(m.TargetValue).StringFixed(2),
				decimalutil.FromNumeric(m.VariancePercentage).StringFixed(2),
				string(m.Status),
			))
		}
	}

	lines = append(lines,
		"",
		"3. VISUAL PROOF & SUBSEA TELEMETRY AUDIT TRAIL",
		"----------------------------------------------------------------",
		fmt.Sprintf("Verified Visual Evidences : %d records", len(bundle.Evidences)),
		fmt.Sprintf("Subsea Telemetry Readings : %d sensor logs", len(bundle.Telemetry)),
	)
	for i, t := range bundle.Telemetry {
		if i >= 10 {
			lines = append(lines, fmt.Sprintf("... and %d more telemetry readings in attached CSV/JSON", len(bundle.Telemetry)-10))
			break
		}
		lines = append(lines, fmt.Sprintf(
			"  %s | Temp=%sC (%s) | Salinity=%s PSU | Vis=%sm | Station=%s",
			t.RecordedAt.Time.UTC().Format("2006-01-02 15:04Z"),
			decimalutil.FromNumeric(t.WaterTemperatureCelsius).StringFixed(2),
			safePDFText(defaultStr(t.TemperatureStatus.String, "n/a")),
			decimalutil.FromNumeric(t.SalinityPsu).StringFixed(2),
			decimalutil.FromNumeric(t.VisibilityMeters).StringFixed(2),
			safePDFText(defaultStr(t.CameraStationCode.String, "n/a")),
		))
	}

	return renderSimplePDF(lines), nil
}

// GenerateESGAuditZIP packages PDF report, metrics CSV, SROI summary, and visual proof manifest into a ZIP archive.
func GenerateESGAuditZIP(bundle ESGReportBundle) ([]byte, error) {
	pdfBytes, err := GenerateESGAuditPDF(bundle)
	if err != nil {
		return nil, fmt.Errorf("failed generating PDF for ZIP: %w", err)
	}
	csvBytes, err := GenerateMetricsCSV(bundle.Metrics)
	if err != nil {
		return nil, fmt.Errorf("failed generating CSV for ZIP: %w", err)
	}

	summaryPayload := map[string]any{
		"report_id":        bundle.Report.ID,
		"company_id":       bundle.Company.ID,
		"legal_name":       bundle.Company.LegalName,
		"reporting_period": bundle.Report.ReportingPeriodLabel,
		"auditor_status":   bundle.Report.AuditorStatus,
		"dashboard":        bundle.Dashboard,
		"sroi":             bundle.SROI,
		"generated_at":     time.Now().UTC().Format(time.RFC3339),
	}
	summaryJSON, err := json.MarshalIndent(summaryPayload, "", "  ")
	if err != nil {
		return nil, err
	}

	visualJSON, err := json.MarshalIndent(map[string]any{
		"evidence_count":  len(bundle.Evidences),
		"telemetry_count": len(bundle.Telemetry),
		"evidences":       bundle.Evidences,
		"telemetry":       bundle.Telemetry,
	}, "", "  ")
	if err != nil {
		return nil, err
	}

	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	files := []struct {
		name string
		data []byte
	}{
		{"esg_audit_report.pdf", pdfBytes},
		{"esg_biodiversity_metrics.csv", csvBytes},
		{"sroi_summary.json", summaryJSON},
		{"visual_proof_manifest.json", visualJSON},
	}
	for _, f := range files {
		entry, err := zw.Create(f.name)
		if err != nil {
			_ = zw.Close()
			return nil, err
		}
		if _, err := entry.Write(f.data); err != nil {
			_ = zw.Close()
			return nil, err
		}
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// GenerateMediaArchiveZIP builds a downloadable ZIP archive of company visual proofs, EXIF metadata, and telemetry logs.
func GenerateMediaArchiveZIP(companyName string, evidences []store.MediaEvidences, telemetry []store.SubseaTelemetryLogs) ([]byte, error) {
	var evCSV bytes.Buffer
	ew := csv.NewWriter(&evCSV)
	_ = ew.Write([]string{"id", "milestone_month", "milestone_title", "media_url", "gps_latitude", "gps_longitude", "depth_meters", "is_verified_healthy", "captured_at"})
	for _, ev := range evidences {
		_ = ew.Write([]string{
			ev.ID.String(),
			fmt.Sprintf("%d", ev.MilestoneMonth.Int32),
			ev.MilestoneTitle.String,
			ev.MediaUrl,
			decimalutil.FromNumeric(ev.GpsLatitude).StringFixed(7),
			decimalutil.FromNumeric(ev.GpsLongitude).StringFixed(7),
			decimalutil.FromNumeric(ev.DepthMeters).StringFixed(2),
			fmt.Sprintf("%t", ev.IsVerifiedHealthy),
			ev.CapturedAt.Time.UTC().Format(time.RFC3339),
		})
	}
	ew.Flush()

	var telCSV bytes.Buffer
	tw := csv.NewWriter(&telCSV)
	_ = tw.Write([]string{"id", "zone_id", "water_temperature_celsius", "temperature_status", "salinity_psu", "visibility_meters", "camera_station_code", "recorded_at"})
	for _, t := range telemetry {
		_ = tw.Write([]string{
			t.ID.String(),
			t.ZoneID.String(),
			decimalutil.FromNumeric(t.WaterTemperatureCelsius).StringFixed(2),
			t.TemperatureStatus.String,
			decimalutil.FromNumeric(t.SalinityPsu).StringFixed(2),
			decimalutil.FromNumeric(t.VisibilityMeters).StringFixed(2),
			t.CameraStationCode.String,
			t.RecordedAt.Time.UTC().Format(time.RFC3339),
		})
	}
	tw.Flush()

	exifJSON, _ := json.MarshalIndent(map[string]any{
		"company":         companyName,
		"exported_at":     time.Now().UTC().Format(time.RFC3339),
		"evidences_count": len(evidences),
		"evidences":       evidences,
	}, "", "  ")

	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, f := range []struct {
		name string
		data []byte
	}{
		{"visual_proof_index.csv", evCSV.Bytes()},
		{"visual_proof_exif.json", exifJSON},
		{"subsea_telemetry.csv", telCSV.Bytes()},
	} {
		w, err := zw.Create(f.name)
		if err != nil {
			_ = zw.Close()
			return nil, err
		}
		if _, err := w.Write(f.data); err != nil {
			_ = zw.Close()
			return nil, err
		}
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// GeneratePRKitZIP packages corporate PR media kit assets, plaque registry, and ESG press release template into a ZIP.
func GeneratePRKitZIP(company store.Companies, frames []store.SpiderFrames, assets []store.CorporatePrAssets, sroi *SROIMetricsDTO) ([]byte, error) {
	var plaqueCSV bytes.Buffer
	pw := csv.NewWriter(&plaqueCSV)
	_ = pw.Write([]string{"frame_code", "inscription_text", "material", "dimensions", "preview_3d_url", "biofouling_status", "last_cleaned_at", "fragments_planted"})
	for _, f := range frames {
		cleaned := ""
		if f.LastCleanedAt.Valid {
			cleaned = f.LastCleanedAt.Time.Format("2006-01-02")
		}
		_ = pw.Write([]string{
			f.FrameCode,
			f.PlaqueInscriptionText.String,
			f.PlaqueMaterial.String,
			f.PlaqueDimensions.String,
			f.Plaque3dPreviewUrl.String,
			f.BiofoulingStatus.String,
			cleaned,
			fmt.Sprintf("%d", f.FragmentsPlanted),
		})
	}
	pw.Flush()

	sroiStr := "N/A"
	units := int32(0)
	if sroi != nil {
		sroiStr = fmt.Sprintf("%.2fx ($%s impact value)", sroi.SROIRatio, sroi.TotalImpactValueUSD)
		units = sroi.TotalUnitsTracked
	}

	pressRelease := fmt.Sprintf(
		"FOR IMMEDIATE RELEASE\n\n%s Advances Ridge-to-Reef Marine Conservation with BioVerse\n\n"+
			"Overview:\n- Corporate Partner: %s (Ticker: %s)\n- Active Sponsored Frames: %d\n- Tracked Conservation Units: %d\n- Verified SROI: %s\n- Compliance Framework: %s / %s\n- Default Plaque Inscription: %s\n",
		company.LegalName,
		company.LegalName,
		defaultStr(company.IdxOjkTicker.String, "Private"),
		len(frames),
		units,
		sroiStr,
		company.MandatoryFramework,
		company.BiodiversityStandard,
		defaultStr(company.DefaultPlaqueInscriptionText.String, company.LegalName),
	)

	manifestJSON, _ := json.MarshalIndent(map[string]any{
		"company_id":   company.ID,
		"legal_name":   company.LegalName,
		"vector_logo":  company.VectorLogoUrl.String,
		"pr_assets":    assets,
		"frames_count": len(frames),
		"generated_at": time.Now().UTC().Format(time.RFC3339),
	}, "", "  ")

	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, f := range []struct {
		name string
		data []byte
	}{
		{"press_release_template.txt", []byte(pressRelease)},
		{"brand_assets_manifest.json", manifestJSON},
		{"plaque_certificates.csv", plaqueCSV.Bytes()},
	} {
		w, err := zw.Create(f.name)
		if err != nil {
			_ = zw.Close()
			return nil, err
		}
		if _, err := w.Write(f.data); err != nil {
			_ = zw.Close()
			return nil, err
		}
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// renderSimplePDF builds a multi-page valid PDF 1.4 file with Courier/Helvetica typography.
func renderSimplePDF(lines []string) []byte {
	const linesPerPage = 48
	var pages [][]string
	for i := 0; i < len(lines); i += linesPerPage {
		end := i + linesPerPage
		if end > len(lines) {
			end = len(lines)
		}
		pages = append(pages, lines[i:end])
	}
	if len(pages) == 0 {
		pages = [][]string{{""}}
	}

	// Object layout:
	// 1: Catalog
	// 2: Pages
	// 3: Font (Courier for aligned tables)
	// For each page p (0..N-1):
	//   pageObj = 4 + p*2
	//   contentObj = 5 + p*2
	var out bytes.Buffer
	out.WriteString("%PDF-1.4\n")

	totalObjs := 3 + len(pages)*2
	offsets := make([]int, totalObjs+1)

	writeObj := func(num int, body string) {
		offsets[num] = out.Len()
		fmt.Fprintf(&out, "%d 0 obj\n%s\nendobj\n", num, body)
	}

	writeObj(1, "<< /Type /Catalog /Pages 2 0 R >>")

	var kids strings.Builder
	for p := range pages {
		fmt.Fprintf(&kids, "%d 0 R ", 4+p*2)
	}
	writeObj(2, fmt.Sprintf("<< /Type /Pages /Kids [ %s] /Count %d >>", kids.String(), len(pages)))
	writeObj(3, "<< /Type /Font /Subtype /Type1 /BaseFont /Courier >>")

	for p, pageLines := range pages {
		pageObj := 4 + p*2
		contentObj := 5 + p*2

		var stream bytes.Buffer
		stream.WriteString("BT\n/F1 9 Tf\n40 760 Td\n14 TL\n")
		for idx, line := range pageLines {
			escaped := escapePDFString(line)
			if idx == 0 {
				fmt.Fprintf(&stream, "(%s) Tj\n", escaped)
			} else {
				fmt.Fprintf(&stream, "T* (%s) Tj\n", escaped)
			}
		}
		stream.WriteString("ET\n")

		writeObj(pageObj, fmt.Sprintf(
			"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Resources << /Font << /F1 3 0 R >> >> /Contents %d 0 R >>",
			contentObj,
		))
		writeObj(contentObj, fmt.Sprintf("<< /Length %d >>\nstream\n%sendstream", stream.Len(), stream.String()))
	}

	xrefPos := out.Len()
	fmt.Fprintf(&out, "xref\n0 %d\n0000000000 65535 f \n", totalObjs+1)
	for i := 1; i <= totalObjs; i++ {
		fmt.Fprintf(&out, "%010d 00000 n \n", offsets[i])
	}
	fmt.Fprintf(&out, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", totalObjs+1, xrefPos)
	return out.Bytes()
}

func escapePDFString(s string) string {
	s = safePDFText(s)
	s = strings.ReplaceAll(s, "\\", "\\\\")
	s = strings.ReplaceAll(s, "(", "\\(")
	s = strings.ReplaceAll(s, ")", "\\)")
	return s
}

func safePDFText(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r >= 32 && r <= 126 {
			b.WriteRune(r)
		} else {
			b.WriteByte(' ')
		}
	}
	return b.String()
}

func defaultStr(v, fallback string) string {
	if strings.TrimSpace(v) == "" {
		return fallback
	}
	return v
}
