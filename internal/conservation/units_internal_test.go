package conservation

import (
	"testing"
	"time"
)

func TestMaskEmail(t *testing.T) {
	cases := map[string]string{
		"budi.santoso@gmail.com": "b***o@g***.com",
		"ab@x.id":                "a***@x***.id",
		"a@bioverse.test":        "a***@b***.test",
		"no-at-sign":             "***",
		"@domain.com":            "***",
		"user@":                  "***",
		"user@localhost":         "u***r@***",
	}
	for in, want := range cases {
		if got := MaskEmail(in); got != want {
			t.Errorf("MaskEmail(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestBuildUnitMilestonesMergesMediaWithPlaceholders(t *testing.T) {
	planted := time.Date(2026, 1, 10, 0, 0, 0, 0, time.UTC)
	older := planted.AddDate(0, 3, 0)
	newer := older.Add(24 * time.Hour)
	recorded := []recordedMilestone{
		{Month: 3, Title: "", MediaURL: "http://s3/old.jpg", IsVerifiedHealthy: true, HealthStatus: "healthy", CapturedAt: older},
		{Month: 3, Title: "Month 3 check", MediaURL: "http://s3/new.jpg", IsVerifiedHealthy: true, HealthStatus: "healthy", CapturedAt: newer},
	}

	got := buildUnitMilestones(mangroveMilestoneTemplates, recorded, planted, "http://stock.jpg")
	if len(got) != 3 {
		t.Fatalf("expected 3 milestones, got %d", len(got))
	}
	for i, month := range []int32{1, 3, 6} {
		if got[i].MilestoneMonth != month {
			t.Errorf("milestone %d: month %d, want %d", i, got[i].MilestoneMonth, month)
		}
	}
	if got[0].HealthStatus != "scheduled" || got[0].MediaURL != "http://stock.jpg" {
		t.Errorf("month 1 should be a scheduled placeholder, got %+v", got[0])
	}
	if got[0].CapturedAt != "2026-02-10T00:00:00Z" {
		t.Errorf("month 1 placeholder date = %s", got[0].CapturedAt)
	}
	if got[1].MediaURL != "http://s3/new.jpg" || got[1].MilestoneTitle != "Month 3 check" || got[1].HealthStatus != "healthy" {
		t.Errorf("month 3 should use the newest photo, got %+v", got[1])
	}
	if got[2].HealthStatus != "scheduled" {
		t.Errorf("month 6 should be scheduled, got %+v", got[2])
	}
}
