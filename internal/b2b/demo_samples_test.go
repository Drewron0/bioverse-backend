package b2b

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// TestWriteDemoSamples regenerates the demo-mode sample report files that the
// B2B web portal serves from public/demo. It downloads the demo photos, so it
// only runs when REPORT_DEMO_DIR is set, e.g.
//   REPORT_DEMO_DIR=../bioverse-frontend/BioVerse/bioverse_b2b_web/public/demo go test -run TestWriteDemoSamples ./internal/b2b/
func TestWriteDemoSamples(t *testing.T) {
	dir := os.Getenv("REPORT_DEMO_DIR")
	if dir == "" {
		t.Skip("set REPORT_DEMO_DIR")
	}
	ev := []MediaEvidenceDTO{
		{ID: "vp-0", FrameCode: "SLM-04A", MilestoneMonth: 0, MilestoneTitle: "Initial Deployment", MediaURL: "https://images.unsplash.com/photo-1582967788606-a171c1080cb0?auto=format&fit=crop&w=700&q=62&fm=jpg", GPSLatitude: "-8.1234", GPSLongitude: "114.4321", DepthMeters: "5.8", IsVerifiedHealthy: true, CapturedAt: "2026-07-18T08:30:00Z"},
		{ID: "ev-m1", FrameCode: "SLM-04A", MilestoneMonth: 1, MilestoneTitle: "Initial Growth", MediaURL: "https://images.unsplash.com/photo-1546026423-cc4642628d2b?auto=format&fit=crop&w=700&q=62&fm=jpg", GPSLatitude: "-8.1234", GPSLongitude: "114.4321", DepthMeters: "5.8", IsVerifiedHealthy: true, CapturedAt: "2026-08-18T09:15:00Z"},
		{ID: "ev-m3", FrameCode: "SLM-04A", MilestoneMonth: 3, MilestoneTitle: "Accelerated Spreading", MediaURL: "https://images.unsplash.com/photo-1583212292454-1fe6229603b7?auto=format&fit=crop&w=700&q=62&fm=jpg", GPSLatitude: "-8.1234", GPSLongitude: "114.4321", DepthMeters: "6.2", IsVerifiedHealthy: true, CapturedAt: "2026-09-18T10:30:00Z"},
		{ID: "ev-m6", FrameCode: "SLM-04A", MilestoneMonth: 6, MilestoneTitle: "Ecosystem Maturation", MediaURL: "https://images.unsplash.com/photo-1544551763-46a013bb70d5?auto=format&fit=crop&w=700&q=62&fm=jpg", GPSLatitude: "-8.1234", GPSLongitude: "114.4321", DepthMeters: "6.4", IsVerifiedHealthy: true, CapturedAt: "2026-10-15T08:45:00Z"},
	}
	photos := fetchEvidencePhotos(context.Background(), ev, 4)
	t.Logf("photos: %d", len(photos))
	base := ESGExportPayload{
		CompanyName: "PT Samudera Nusantara Tbk", OJKTicker: "SMDR", Framework: "POJK_51_2017", BiodiversityStd: "GRI_304",
		AssuranceGrade: "Grade_A", AuditorStatus: "certified", ReportingFrequency: "quarterly",
		FragmentsTotal: 12450, AnnualTarget: 10000, SurvivalRate: 84.2, BenchmarkRate: 66.67, SROIRatio: 4.12, TargetSROI: 3.56,
		Metrics: []BiodiversityMetricDTO{
			{IndicatorName: "Hard Coral Cover Percentage", Unit: "%", BaselineValue: "14.2", CurrentValue: "38.6", TargetValue: "30.0", VariancePercentage: "24.4", Status: "compliant"},
			{IndicatorName: "Reef Fish Biomass Density", Unit: "g/100m²", BaselineValue: "420", CurrentValue: "1180", TargetValue: "800", VariancePercentage: "181.0", Status: "compliant"},
			{IndicatorName: "Coral Acclimatization Rate", Unit: "%", BaselineValue: "66.67", CurrentValue: "84.20", TargetValue: "66.67", VariancePercentage: "17.5", Status: "compliant"},
			{IndicatorName: "Shannon-Wiener Index (H')", Unit: "index", BaselineValue: "1.12", CurrentValue: "2.64", TargetValue: "2.20", VariancePercentage: "135.7", Status: "compliant"},
		},
		Evidences: ev,
		Photos:    photos,
		Frames: []SpiderFrameDTO{
			{FrameCode: "SLM-04A", ZoneName: "Bangsring & Nusa Penida Zone", DepthMeters: "6.20", Latitude: "-8.1234", Longitude: "114.4321", FragmentsPlanted: 15, MaxCapacityFragments: 15, HealthStatus: "healthy"},
			{FrameCode: "SLM-04B", ZoneName: "Monitoring Station Alpha", DepthMeters: "5.80", Latitude: "-8.1241", Longitude: "114.4335", FragmentsPlanted: 14, MaxCapacityFragments: 15, HealthStatus: "healthy"},
		},
		Telemetry: &TelemetrySnapshotDTO{ZoneName: "Bangsring Station Alpha", WaterTemperatureCelsius: "27.4", TemperatureStatus: "normal", SalinityPSU: "34.2", VisibilityMeters: "12.5", CameraStationCode: "Akaso Brave 4K #02", RecordedAt: "2026-11-28T07:00:00Z"},
	}
	q3 := base
	q3.ReportID, q3.Title, q3.PeriodLabel, q3.Pojk51Readiness = "0193297a-96e0-7988-9271-e0e649ce4991", "FY 2026 Q3 POJK 51 & GRI 304 Marine Biodiversity Audit", "Q3 2026", 100
	q3.GeneratedAt = time.Date(2026, 10, 20, 9, 0, 0, 0, time.UTC)
	q2 := base
	q2.ReportID, q2.Title, q2.PeriodLabel, q2.Pojk51Readiness = "0193297a-96e0-7988-9271-e0e649ce4992", "FY 2026 Q2 Baseline Reef Deployment & Survival Verification", "Q2 2026", 88.5
	q2.GeneratedAt = time.Date(2026, 7, 19, 9, 0, 0, 0, time.UTC)
	q2.Evidences, q2.FragmentsTotal = ev[:2], 6200
	archive, err := BuildMediaArchiveZIP(base.CompanyName, base.Frames, base.Telemetry, ev)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "bioverse-media-archive.zip"), archive, 0o644); err != nil {
		t.Fatal(err)
	}
	kit, err := BuildPRKitZIP(base.CompanyName, base.OJKTicker, "PT SAMUDERA NUSANTARA TBK - BANGSRING REEF GUARDIAN", base.Frames, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "bioverse-pr-media-kit.zip"), kit, 0o644); err != nil {
		t.Fatal(err)
	}
	for name, p := range map[string]*ESGExportPayload{"q3-2026": &q3, "q2-2026": &q2} {
		if err := os.WriteFile(filepath.Join(dir, "bioverse-esg-report-"+name+".pdf"), BuildESGPDF(p), 0o644); err != nil {
			t.Fatal(err)
		}
		z, err := BuildESGZIP(p)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "bioverse-esg-bundle-"+name+".zip"), z, 0o644); err != nil {
			t.Fatal(err)
		}
	}
}
