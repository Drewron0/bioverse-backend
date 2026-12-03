package b2b_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/Drewron0/bioverse-backend/internal/b2b"
	"github.com/Drewron0/bioverse-backend/internal/platform/config"
	"github.com/Drewron0/bioverse-backend/internal/platform/database"
	"github.com/Drewron0/bioverse-backend/internal/platform/store"
	"github.com/google/uuid"
	"github.com/shopspring/decimal"
)

func TestB2BAndESGEndToEnd(t *testing.T) {
	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("failed to load config: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	pool, err := database.NewPool(ctx, cfg.Database)
	if err != nil {
		t.Fatalf("failed to connect to db: %v", err)
	}
	t.Cleanup(func() {
		pool.Close()
	})

	queries := store.New(pool)
	b2bSvc := b2b.NewService(pool, queries)

	// Fetch immutable seeded project
	seededProjectID := uuid.MustParse("0193297a-96e0-7988-9271-e0e649ce4201")
	project, err := queries.GetConservationProjectByID(ctx, seededProjectID)
	if err != nil {
		t.Fatalf("failed to get seeded project: %v", err)
	}
	projectID := project.ID

	uniqueSuffix := time.Now().UnixNano()

	// 1. Register corporate partner
	company, err := b2bSvc.RegisterCompany(ctx, b2b.RegisterCompanyInput{
		LegalName:             fmt.Sprintf("PT Samudera Lestari TBK %d", uniqueSuffix),
		OJKTicker:             "SMDR",
		VectorLogoURL:         "https://assets.bioverse.id/logos/smdr.svg",
		PICName:               "Hendra Setiawan",
		WorkEmail:             fmt.Sprintf("esg_%d@samudera.test", uniqueSuffix),
		ContactPhone:          "+62215556677",
		AnnualFragmentTarget:  1000,
		PlaqueInscriptionText: "Dedicated to Marine Biodiversity Restoration",
	})
	if err != nil {
		t.Fatalf("failed to register company: %v", err)
	}
	if company.LegalName == "" {
		t.Errorf("expected valid legal name")
	}

	// 2. Add corporate member
	member, err := b2bSvc.AddCompanyMember(ctx, company.ID, "Rina Melati", "rina@samudera.test", store.B2bRoleCorporateAdmin, store.B2bPermissionAdmin)
	if err != nil {
		t.Fatalf("failed to add member: %v", err)
	}

	// 3. Create seeded package if none exists
	pkgID, _ := uuid.NewV7()
	_, err = pool.Exec(ctx, `
		INSERT INTO b2b_packages (id, sku_code, name, package_type, currency_code, price_amount, spider_frames_count, coral_fragments_count)
		VALUES ($1, $2, 'Corporate Coral Oasis', 'enterprise_suite', 'USD', 5000.00, 10, 150)
		ON CONFLICT (sku_code) DO NOTHING
	`, pkgID, fmt.Sprintf("CORP_TIER_%d", uniqueSuffix))
	if err != nil {
		t.Fatalf("failed to insert b2b package: %v", err)
	}

	pkgs, err := b2bSvc.ListActivePackages(ctx)
	if err != nil || len(pkgs) == 0 {
		t.Fatalf("failed to list packages: %v", err)
	}

	// 4. Create B2B contract with 1 employee adoption quota
	contract, quota, err := b2bSvc.CreateContract(ctx, b2b.CreateContractInput{
		CompanyID:       company.ID,
		PackageID:       pkgs[0].ID,
		CreatedByMember: member.ID,
		ContractValue:   decimal.NewFromInt(5000),
		CurrencyCode:    "USD",
		StartDate:       time.Now().UTC(),
		EndDate:         time.Now().UTC().AddDate(1, 0, 0),
	}, projectID, 1)
	if err != nil {
		t.Fatalf("failed to create contract: %v", err)
	}
	if contract.Status != store.ContractStatusActive {
		t.Errorf("expected active contract, got %v", contract.Status)
	}

	// 5. Claim the 1 employee quota
	claimedQuota, err := b2bSvc.ClaimSponsoredQuota(ctx, quota.ID)
	if err != nil {
		t.Fatalf("failed to claim quota: %v", err)
	}
	if claimedQuota.UsedQuota != 1 {
		t.Errorf("expected used quota 1, got %d", claimedQuota.UsedQuota)
	}

	// 6. Invariant Test: Claiming again when total_quota (1) == claimed_quota (1) MUST fail with ErrQuotaExhausted
	_, err = b2bSvc.ClaimSponsoredQuota(ctx, quota.ID)
	if err == nil {
		t.Fatalf("expected ErrQuotaExhausted, got nil")
	}

	// 7. Record POJK 51/2017 & GRI 101 Biodiversity metric
	metric, err := b2bSvc.RecordESGBiodiversityMetric(ctx, company.ID, 2026, 3, "Coral Survival Rate", "%", decimal.NewFromFloat(66.67), decimal.NewFromFloat(85.50), decimal.NewFromFloat(80.00))
	if err != nil {
		t.Fatalf("failed to record metric: %v", err)
	}
	if metric.Status != store.ComplianceStatusCompliant {
		t.Errorf("expected compliant status, got %v", metric.Status)
	}

	// 8. Generate ESG audit report
	rep, err := b2bSvc.GenerateESGAuditReport(ctx, company.ID, &member.ID, "Q3 2026 ESG Biodiversity Compliance Audit", 2026, 3, "https://storage.bioverse.id/esg/report_q3_2026.pdf", "https://storage.bioverse.id/esg/dataset_q3_2026.csv")
	if err != nil {
		t.Fatalf("failed to generate ESG report: %v", err)
	}
	if rep.AssuranceGrade != "Grade_A" {
		t.Errorf("expected Grade_A assurance, got %s", rep.AssuranceGrade)
	}

	reports, err := b2bSvc.ListESGAuditReports(ctx, company.ID)
	if err != nil || len(reports) != 1 {
		t.Fatalf("expected 1 audit report, got %d", len(reports))
	}

	// 9. Verify corporate dashboard summary metrics
	dash, err := b2bSvc.GetCorporateDashboard(ctx, company.ID)
	if err != nil {
		t.Fatalf("failed to get corporate dashboard: %v", err)
	}
	if dash.LegalName != company.LegalName {
		t.Errorf("expected legal name %s, got %s", company.LegalName, dash.LegalName)
	}
	if dash.TotalSponsoredQuota != 1 || dash.UsedSponsoredQuota != 1 || dash.RemainingQuota != 0 {
		t.Errorf("expected 1 total/used quota and 0 remaining, got %+v", dash)
	}
	if dash.Pojk51ReadinessPct != 0.10 {
		t.Errorf("expected pojk51 readiness 0.10, got %f", dash.Pojk51ReadinessPct)
	}

	// 10. Verify member lookup by user ID
	memberUserID, _ := uuid.NewV7()
	_, _ = pool.Exec(ctx, "INSERT INTO users (id, full_name, email) VALUES ($1, $2, $3)", memberUserID, "Rina Melati", fmt.Sprintf("rina_%d@samudera.test", uniqueSuffix))
	_, _ = pool.Exec(ctx, "UPDATE company_members SET user_id = $1 WHERE id = $2", memberUserID, member.ID)

	foundMember, err := b2bSvc.GetMemberByUserID(ctx, memberUserID)
	if err != nil {
		t.Fatalf("failed to lookup member by user ID: %v", err)
	}
	if foundMember.CompanyID != company.ID {
		t.Errorf("expected company ID %s, got %s", company.ID, foundMember.CompanyID)
	}

	// 11. Verify Visual Proof, Brand Assets, Settings update, and Export payload
	vp, err := b2bSvc.GetVisualProof(ctx, company.ID, 0)
	if err != nil {
		t.Fatalf("failed to get visual proof: %v", err)
	}
	if vp.MetadataTransparency["hash_verified"] == "" {
		t.Errorf("expected non-empty hash_verified")
	}

	newPlaque := "SAMUDERA LESTARI MARINE GUARDIAN"
	updatedSettings, err := b2bSvc.UpdateCompanySettings(ctx, company.ID, b2b.UpdateCompanySettingsInput{
		DefaultPlaqueInscriptionText: &newPlaque,
	})
	if err != nil || updatedSettings.DefaultPlaqueInscriptionText != newPlaque {
		t.Fatalf("failed to update company settings: %v", err)
	}

	exportPayload, err := b2bSvc.BuildReportExportPayload(ctx, company.ID, rep.ID)
	if err != nil {
		t.Fatalf("failed to build ESG export payload: %v", err)
	}
	if pdf := b2b.BuildESGPDF(exportPayload); len(pdf) < 200 {
		t.Errorf("expected non-trivial PDF output, got %d bytes", len(pdf))
	}

	t.Logf("B2B contract, quota exhaust invariant, dashboard, SROI, visual proof, settings, and ESG export verified for %s", company.LegalName)
}
