package b2b

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/Drewron0/bioverse-backend/internal/platform/database"
	"github.com/Drewron0/bioverse-backend/internal/platform/decimalutil"
	"github.com/Drewron0/bioverse-backend/internal/platform/store"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shopspring/decimal"
)

var (
	// ErrCompanyNotFound indicates company not found.
	ErrCompanyNotFound = errors.New("company record not found")
	// ErrQuotaExhausted indicates sponsored coral quota fully claimed.
	ErrQuotaExhausted = errors.New("sponsored adoption quota is fully claimed")
	// ErrPackageNotFound indicates B2B sponsorship package not found.
	ErrPackageNotFound = errors.New("b2b package not found")
	// ErrReportNotFound indicates ESG audit report not found for this company.
	ErrReportNotFound = errors.New("esg audit report not found")
	// ErrFrameNotOwnedByCompany indicates spider frame does not belong to the tenant company.
	ErrFrameNotOwnedByCompany = errors.New("spider frame does not belong to this company")
	// ErrServiceRequestNotFound indicates field service request not found.
	ErrServiceRequestNotFound = errors.New("field service request not found")
)

// Service coordinates B2B corporate partnerships, contracts, quotas, and ESG compliance reporting.
type Service struct {
	pool  *pgxpool.Pool
	store store.Querier
}

// NewService constructs a new B2B domain service.
func NewService(pool *pgxpool.Pool, q store.Querier) *Service {
	return &Service{
		pool:  pool,
		store: q,
	}
}

// RegisterCompanyInput defines onboarding payload for a corporate partner.
type RegisterCompanyInput struct {
	LegalName             string
	OJKTicker             string
	VectorLogoURL         string
	PICName               string
	WorkEmail             string
	ContactPhone          string
	AnnualFragmentTarget  int32
	PlaqueInscriptionText string
}

// RegisterCompany creates a corporate partner entity.
func (s *Service) RegisterCompany(ctx context.Context, in RegisterCompanyInput) (*store.Companies, error) {
	compID, _ := uuid.NewV7()
	c, err := s.store.CreateCompany(ctx, store.CreateCompanyParams{
		ID:                            compID,
		LegalName:                     in.LegalName,
		IdxOjkTicker:                  pgtype.Text{String: in.OJKTicker, Valid: in.OJKTicker != ""},
		VectorLogoUrl:                 pgtype.Text{String: in.VectorLogoURL, Valid: in.VectorLogoURL != ""},
		PicName:                       in.PICName,
		WorkEmail:                     in.WorkEmail,
		ContactPhone:                  in.ContactPhone,
		MandatoryFramework:            "POJK_51_2017",
		BiodiversityStandard:          "GRI_101",
		ReportingFrequency:            "quarterly",
		AnnualFragmentTarget:          in.AnnualFragmentTarget,
		DefaultPlaqueInscriptionText: pgtype.Text{String: in.PlaqueInscriptionText, Valid: in.PlaqueInscriptionText != ""},
	})
	if err != nil {
		return nil, fmt.Errorf("failed to register company: %w", err)
	}
	return &c, nil
}

// GetCompany retrieves company details.
func (s *Service) GetCompany(ctx context.Context, id uuid.UUID) (*store.Companies, error) {
	c, err := s.store.GetCompanyByID(ctx, id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrCompanyNotFound
		}
		return nil, err
	}
	return &c, nil
}

// ListCompanies returns all corporate partners.
func (s *Service) ListCompanies(ctx context.Context) ([]store.Companies, error) {
	return s.store.ListCompanies(ctx)
}

// AddCompanyMember invites/adds a team member or auditor to the company portal.
func (s *Service) AddCompanyMember(ctx context.Context, companyID uuid.UUID, fullName, email string, role store.B2bRole, perm store.B2bPermission) (*store.CompanyMembers, error) {
	mID, _ := uuid.NewV7()
	var userUUID pgtype.UUID
	if user, err := s.store.GetUserByEmail(ctx, strings.ToLower(strings.TrimSpace(email))); err == nil {
		userUUID = pgtype.UUID{Bytes: user.ID, Valid: true}
	}

	member, err := s.store.CreateCompanyMember(ctx, store.CreateCompanyMemberParams{
		ID:           mID,
		CompanyID:    companyID,
		UserID:       userUUID,
		InvitedEmail: email,
		FullName:     fullName,
		Role:         role,
		Permission:   perm,
		IsAccepted:   true,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to add company member: %w", err)
	}
	return &member, nil
}

// ListCompanyMembers retrieves team members for a company.
func (s *Service) ListCompanyMembers(ctx context.Context, companyID uuid.UUID) ([]store.CompanyMembers, error) {
	return s.store.ListCompanyMembers(ctx, companyID)
}

// ListActivePackages returns corporate sponsorship tier packages.
func (s *Service) ListActivePackages(ctx context.Context) ([]store.B2bPackages, error) {
	return s.store.ListActiveB2BPackages(ctx)
}

// CreateContractInput defines contract payload.
type CreateContractInput struct {
	CompanyID       uuid.UUID
	PackageID       uuid.UUID
	CreatedByMember uuid.UUID
	ContractValue   decimal.Decimal
	CurrencyCode    string
	StartDate       time.Time
	EndDate         time.Time
}

// CreateContract creates a corporate sponsorship agreement and initializes employee adoption quota.
func (s *Service) CreateContract(ctx context.Context, in CreateContractInput, projectID uuid.UUID, employeeQuota int32) (*store.B2bContracts, *store.SponsoredAdoptionQuotas, error) {
	contractID, _ := uuid.NewV7()

	var contract store.B2bContracts
	var quota store.SponsoredAdoptionQuotas

	err := database.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		txStore := store.New(tx)

		c, err := txStore.CreateB2BContract(ctx, store.CreateB2BContractParams{
			ID:                contractID,
			CompanyID:         in.CompanyID,
			PackageID:         in.PackageID,
			CreatedByMemberID: in.CreatedByMember,
			Status:            store.ContractStatusActive,
			CurrencyCode:      in.CurrencyCode,
			ContractValue:     decimalutil.ToNumeric(in.ContractValue),
			StartDate:         pgtype.Date{Time: in.StartDate, Valid: true},
			EndDate:           pgtype.Date{Time: in.EndDate, Valid: true},
			AutoRenew:         false,
		})
		if err != nil {
			return fmt.Errorf("failed to create contract: %w", err)
		}
		contract = c

		quotaID, _ := uuid.NewV7()
		q, err := txStore.CreateSponsoredAdoptionQuota(ctx, store.CreateSponsoredAdoptionQuotaParams{
			ID:         quotaID,
			CompanyID:  in.CompanyID,
			ContractID: contractID,
			ProjectID:  projectID,
			TotalQuota: employeeQuota,
		})
		if err != nil {
			return fmt.Errorf("failed to create adoption quota: %w", err)
		}
		quota = q

		return nil
	})
	if err != nil {
		return nil, nil, err
	}

	return &contract, &quota, nil
}

// ClaimSponsoredQuota claims 1 fragment from company sponsored quota (employee free adoption).
func (s *Service) ClaimSponsoredQuota(ctx context.Context, quotaID uuid.UUID) (*store.SponsoredAdoptionQuotas, error) {
	q, err := s.store.ClaimSponsoredQuota(ctx, quotaID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrQuotaExhausted
		}
		return nil, fmt.Errorf("failed to claim sponsored quota: %w", err)
	}
	return &q, nil
}

// RecordESGBiodiversityMetric records biodiversity indicators for POJK 51/2017 & GRI 101 compliance.
func (s *Service) RecordESGBiodiversityMetric(ctx context.Context, companyID uuid.UUID, year, quarter int32, indicator, unit string, baseline, current, target decimal.Decimal) (*store.EsgBiodiversityMetrics, error) {
	var variance decimal.Decimal
	if !baseline.IsZero() {
		variance = current.Sub(baseline).Div(baseline).Mul(decimal.NewFromInt(100)).Round(2)
	}
	status := store.ComplianceStatusCompliant
	if current.LessThan(target) {
		status = store.ComplianceStatusAtRisk
	}

	mID, _ := uuid.NewV7()
	metric, err := s.store.CreateESGBiodiversityMetric(ctx, store.CreateESGBiodiversityMetricParams{
		ID:                 mID,
		CompanyID:          companyID,
		FiscalYear:         year,
		FiscalQuarter:      quarter,
		IndicatorName:      indicator,
		Unit:               unit,
		BaselineValue:      decimalutil.ToNumeric(baseline),
		CurrentValue:       decimalutil.ToNumeric(current),
		TargetValue:        decimalutil.ToNumeric(target),
		VariancePercentage: decimalutil.ToNumeric(variance),
		Status:             status,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to record ESG metric: %w", err)
	}
	return &metric, nil
}

// GenerateESGAuditReport creates a structured ESG audit report.
func (s *Service) GenerateESGAuditReport(ctx context.Context, companyID uuid.UUID, memberID *uuid.UUID, title string, year, quarter int32, pdfURL, csvURL string) (*store.EsgAuditReports, error) {
	repID, _ := uuid.NewV7()
	var memID pgtype.UUID
	if memberID != nil {
		memID = pgtype.UUID{Bytes: *memberID, Valid: true}
	}

	sum, _ := s.store.GetCompanyDashboardSummary(ctx, companyID)
	readiness := decimal.Zero
	if sum.AnnualFragmentTarget > 0 {
		readiness = decimal.NewFromInt(int64(sum.UsedSponsoredQuota)).
			Div(decimal.NewFromInt(int64(sum.AnnualFragmentTarget))).
			Mul(decimal.NewFromInt(100)).
			Round(2)
		if readiness.GreaterThan(decimal.NewFromInt(100)) {
			readiness = decimal.NewFromInt(100)
		}
	}

	rep, err := s.store.CreateESGAuditReport(ctx, store.CreateESGAuditReportParams{
		ID:                   repID,
		CompanyID:            companyID,
		GeneratedByMemberID: memID,
		Title:                title,
		FiscalYear:           year,
		FiscalQuarter:        quarter,
		ReportingPeriodLabel: fmt.Sprintf("Q%d %d", quarter, year),
		Pojk51ReadinessPct:   decimalutil.ToNumeric(readiness),
		GriCriteriaMet:       12,
		AssuranceGrade:       "Grade_A",
		ChapterPdfUrl:        pgtype.Text{String: pdfURL, Valid: pdfURL != ""},
		RawDatasetCsvUrl:     pgtype.Text{String: csvURL, Valid: csvURL != ""},
		AuditorStatus:        store.ReportAuditStatusCertified,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to generate ESG audit report: %w", err)
	}
	return &rep, nil
}

// ListESGAuditReports returns all generated reports for a company.
func (s *Service) ListESGAuditReports(ctx context.Context, companyID uuid.UUID) ([]store.EsgAuditReports, error) {
	return s.store.ListESGAuditReportsByCompany(ctx, companyID)
}

// CorporateDashboardDTO provides an overview of adoption targets and impact for corporate partners.
type CorporateDashboardDTO struct {
	CompanyID            string          `json:"company_id"`
	LegalName            string          `json:"legal_name"`
	AnnualFragmentTarget int32           `json:"annual_fragment_target"`
	TotalSponsoredQuota  int32           `json:"total_sponsored_quota"`
	UsedSponsoredQuota   int32           `json:"used_sponsored_quota"`
	RemainingQuota       int32           `json:"remaining_quota"`
	Pojk51ReadinessPct   float64         `json:"pojk51_readiness_pct"`
	SROI                 *SROIMetricsDTO `json:"sroi,omitempty"`
}

// GetMemberByUserID looks up the company membership for an authenticated user.
func (s *Service) GetMemberByUserID(ctx context.Context, userID uuid.UUID) (*store.CompanyMembers, error) {
	mem, err := s.store.GetCompanyMemberByUserID(ctx, pgtype.UUID{Bytes: userID, Valid: true})
	if err == nil {
		return &mem, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	}

	// Self-healing fallback: if member was invited by email before registration, link user_id now
	user, err := s.store.GetUserByID(ctx, userID)
	if err != nil {
		return nil, errors.New("user is not an active member of any registered corporate company")
	}

	_ = s.store.LinkCompanyMemberUserByEmail(ctx, store.LinkCompanyMemberUserByEmailParams{
		InvitedEmail: user.Email,
		UserID:       pgtype.UUID{Bytes: userID, Valid: true},
	})

	linkedMem, err := s.store.GetCompanyMemberByUserID(ctx, pgtype.UUID{Bytes: userID, Valid: true})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, errors.New("user is not an active member of any registered corporate company")
		}
		return nil, err
	}
	return &linkedMem, nil
}

// GetCorporateDashboard returns progress metrics for the corporate client.
func (s *Service) GetCorporateDashboard(ctx context.Context, companyID uuid.UUID) (*CorporateDashboardDTO, error) {
	sum, err := s.store.GetCompanyDashboardSummary(ctx, companyID)
	if err != nil {
		return nil, fmt.Errorf("failed to get corporate dashboard summary: %w", err)
	}

	remaining := sum.TotalSponsoredQuota - sum.UsedSponsoredQuota
	if remaining < 0 {
		remaining = 0
	}

	readiness := decimal.Zero
	if sum.AnnualFragmentTarget > 0 {
		readiness = decimal.NewFromInt(int64(sum.UsedSponsoredQuota)).
			Div(decimal.NewFromInt(int64(sum.AnnualFragmentTarget))).
			Mul(decimal.NewFromInt(100)).
			Round(2)
		if readiness.GreaterThan(decimal.NewFromInt(100)) {
			readiness = decimal.NewFromInt(100)
		}
	}

	readinessFloat, _ := readiness.Float64()

	sroi, _ := s.CalculateSROI(ctx, companyID)

	return &CorporateDashboardDTO{
		CompanyID:            sum.CompanyID.String(),
		LegalName:            sum.LegalName,
		AnnualFragmentTarget: sum.AnnualFragmentTarget,
		TotalSponsoredQuota:  sum.TotalSponsoredQuota,
		UsedSponsoredQuota:   sum.UsedSponsoredQuota,
		RemainingQuota:       remaining,
		Pojk51ReadinessPct:   readinessFloat,
		SROI:                 sroi,
	}, nil
}


// ListESGMetrics returns biodiversity metrics for a company, optionally filtered by fiscal year.
func (s *Service) ListESGMetrics(ctx context.Context, companyID uuid.UUID, fiscalYear *int32) ([]store.EsgBiodiversityMetrics, error) {
	if fiscalYear != nil && *fiscalYear > 0 {
		return s.store.ListESGMetricsByCompany(ctx, store.ListESGMetricsByCompanyParams{
			CompanyID:  companyID,
			FiscalYear: *fiscalYear,
		})
	}
	return s.store.ListAllESGMetricsByCompany(ctx, companyID)
}

// BuildESGReportBundle gathers all company data required to render PDF, CSV, or ZIP ESG reports.
func (s *Service) BuildESGReportBundle(ctx context.Context, companyID, reportID uuid.UUID) (*ESGReportBundle, error) {
	comp, err := s.GetCompany(ctx, companyID)
	if err != nil {
		return nil, err
	}

	rep, err := s.store.GetESGAuditReportByID(ctx, store.GetESGAuditReportByIDParams{
		ID:        reportID,
		CompanyID: companyID,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrReportNotFound
		}
		return nil, err
	}

	dash, _ := s.GetCorporateDashboard(ctx, companyID)
	sroi, _ := s.CalculateSROI(ctx, companyID)

	metrics, err := s.store.ListESGMetricsByCompany(ctx, store.ListESGMetricsByCompanyParams{
		CompanyID:  companyID,
		FiscalYear: rep.FiscalYear,
	})
	if err != nil || len(metrics) == 0 {
		metrics, _ = s.store.ListAllESGMetricsByCompany(ctx, companyID)
	}

	compUUID := pgtype.UUID{Bytes: companyID, Valid: true}
	evidences, _ := s.store.ListMediaEvidencesByCompanyID(ctx, store.ListMediaEvidencesByCompanyIDParams{
		CompanyID: compUUID,
		Limit:     100,
		Offset:    0,
	})
	telemetry, _ := s.store.ListSubseaTelemetryLogsByCompany(ctx, store.ListSubseaTelemetryLogsByCompanyParams{
		CompanyID: compUUID,
		Limit:     50,
		Offset:    0,
	})

	return &ESGReportBundle{
		Company:   *comp,
		Report:    rep,
		Dashboard: dash,
		SROI:      sroi,
		Metrics:   metrics,
		Evidences: evidences,
		Telemetry: telemetry,
	}, nil
}

// VisualProofResponse aggregates company-scoped 4K photo evidences, GPS/EXIF data, subsea telemetry, and frames.
type VisualProofResponse struct {
	CompanyID uuid.UUID                   `json:"company_id"`
	Frames    []store.SpiderFrames        `json:"frames"`
	Evidences []store.MediaEvidences      `json:"evidences"`
	Telemetry []store.SubseaTelemetryLogs `json:"telemetry"`
}

// GetVisualProof returns tenant-scoped visual proof photos, EXIF metadata, frames, and marine sensor telemetry.
func (s *Service) GetVisualProof(ctx context.Context, companyID uuid.UUID, limit, offset int32) (*VisualProofResponse, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	if offset < 0 {
		offset = 0
	}

	compUUID := pgtype.UUID{Bytes: companyID, Valid: true}
	frames, err := s.store.ListSpiderFramesByCompanyID(ctx, compUUID)
	if err != nil {
		return nil, fmt.Errorf("failed to list company frames: %w", err)
	}
	evidences, err := s.store.ListMediaEvidencesByCompanyID(ctx, store.ListMediaEvidencesByCompanyIDParams{
		CompanyID: compUUID,
		Limit:     limit,
		Offset:    offset,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to list company media evidences: %w", err)
	}
	telemetry, err := s.store.ListSubseaTelemetryLogsByCompany(ctx, store.ListSubseaTelemetryLogsByCompanyParams{
		CompanyID: compUUID,
		Limit:     limit,
		Offset:    offset,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to list company telemetry: %w", err)
	}

	if frames == nil {
		frames = []store.SpiderFrames{}
	}
	if evidences == nil {
		evidences = []store.MediaEvidences{}
	}
	if telemetry == nil {
		telemetry = []store.SubseaTelemetryLogs{}
	}

	return &VisualProofResponse{
		CompanyID: companyID,
		Frames:    frames,
		Evidences: evidences,
		Telemetry: telemetry,
	}, nil
}

// BrandAssetsResponse bundles plaque 3D previews, cleaning logs, and corporate PR media assets.
type BrandAssetsResponse struct {
	CompanyID                    uuid.UUID                    `json:"company_id"`
	LegalName                    string                       `json:"legal_name"`
	VectorLogoURL                string                       `json:"vector_logo_url,omitempty"`
	DefaultPlaqueInscriptionText string                       `json:"default_plaque_inscription_text,omitempty"`
	Frames                       []store.SpiderFrames         `json:"frames"`
	PRAssets                     []store.CorporatePrAssets    `json:"pr_assets"`
	CleaningLogs                 []store.FieldServiceRequests `json:"cleaning_logs"`
}

// GetBrandAssets returns plaque metadata, cleaning history, and PR media assets for a corporate partner.
func (s *Service) GetBrandAssets(ctx context.Context, companyID uuid.UUID) (*BrandAssetsResponse, error) {
	comp, err := s.GetCompany(ctx, companyID)
	if err != nil {
		return nil, err
	}

	compUUID := pgtype.UUID{Bytes: companyID, Valid: true}
	frames, err := s.store.ListSpiderFramesByCompanyID(ctx, compUUID)
	if err != nil {
		return nil, fmt.Errorf("failed to list frames: %w", err)
	}
	assets, err := s.store.ListCorporatePRAssetsByCompanyID(ctx, companyID)
	if err != nil {
		return nil, fmt.Errorf("failed to list PR assets: %w", err)
	}
	logs, err := s.store.ListFieldServiceRequestsByCompanyID(ctx, store.ListFieldServiceRequestsByCompanyIDParams{
		CompanyID: companyID,
		Limit:     50,
		Offset:    0,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to list plaque cleaning logs: %w", err)
	}

	if frames == nil {
		frames = []store.SpiderFrames{}
	}
	if assets == nil {
		assets = []store.CorporatePrAssets{}
	}
	if logs == nil {
		logs = []store.FieldServiceRequests{}
	}

	return &BrandAssetsResponse{
		CompanyID:                    comp.ID,
		LegalName:                    comp.LegalName,
		VectorLogoURL:                comp.VectorLogoUrl.String,
		DefaultPlaqueInscriptionText: comp.DefaultPlaqueInscriptionText.String,
		Frames:                       frames,
		PRAssets:                     assets,
		CleaningLogs:                 logs,
	}, nil
}

// CreateServiceRequestInput defines a B2B request for diver cleaning, inspection, or plaque maintenance.
type CreateServiceRequestInput struct {
	SpiderFrameID uuid.UUID
	RequestType   store.RequestType
	AgreedFeeIDR  decimal.Decimal
	ScheduledDate *time.Time
}

// CreateServiceRequest creates a field service request scoped to a frame owned by the company.
func (s *Service) CreateServiceRequest(ctx context.Context, companyID, memberID uuid.UUID, in CreateServiceRequestInput) (*store.FieldServiceRequests, error) {
	frames, err := s.store.ListSpiderFramesByCompanyID(ctx, pgtype.UUID{Bytes: companyID, Valid: true})
	if err != nil {
		return nil, fmt.Errorf("failed to verify frame ownership: %w", err)
	}
	owned := false
	for _, f := range frames {
		if f.ID == in.SpiderFrameID {
			owned = true
			break
		}
	}
	if !owned {
		return nil, ErrFrameNotOwnedByCompany
	}

	var schedDate pgtype.Date
	if in.ScheduledDate != nil && !in.ScheduledDate.IsZero() {
		schedDate = pgtype.Date{Time: *in.ScheduledDate, Valid: true}
	}

	reqID, _ := uuid.NewV7()
	rec, err := s.store.CreateFieldServiceRequest(ctx, store.CreateFieldServiceRequestParams{
		ID:                  reqID,
		CompanyID:           companyID,
		SpiderFrameID:       in.SpiderFrameID,
		RequestedByMemberID: memberID,
		RequestType:         in.RequestType,
		Status:              store.RequestStatusRequested,
		AgreedFeeIdr:        decimalutil.ToNumeric(in.AgreedFeeIDR),
		ScheduledDate:       schedDate,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to create service request: %w", err)
	}
	return &rec, nil
}

// ListServiceRequests lists plaque cleaning and maintenance service requests for a company.
func (s *Service) ListServiceRequests(ctx context.Context, companyID uuid.UUID, limit, offset int32) ([]store.FieldServiceRequests, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	if offset < 0 {
		offset = 0
	}
	items, err := s.store.ListFieldServiceRequestsByCompanyID(ctx, store.ListFieldServiceRequestsByCompanyIDParams{
		CompanyID: companyID,
		Limit:     limit,
		Offset:    offset,
	})
	if err != nil {
		return nil, err
	}
	if items == nil {
		items = []store.FieldServiceRequests{}
	}
	return items, nil
}

// CompleteServiceRequest marks a field service request completed and updates plaque cleaning status on the spider frame.
func (s *Service) CompleteServiceRequest(ctx context.Context, requestID uuid.UUID, operatorID *uuid.UUID, resultMediaURL string) (*store.FieldServiceRequests, error) {
	var opUUID pgtype.UUID
	if operatorID != nil {
		opUUID = pgtype.UUID{Bytes: *operatorID, Valid: true}
	}
	var mediaText pgtype.Text
	if strings.TrimSpace(resultMediaURL) != "" {
		mediaText = pgtype.Text{String: strings.TrimSpace(resultMediaURL), Valid: true}
	}

	var completed store.FieldServiceRequests
	err := database.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		txStore := store.New(tx)
		rec, err := txStore.CompleteFieldServiceRequest(ctx, store.CompleteFieldServiceRequestParams{
			ID:                 requestID,
			AssignedOperatorID: opUUID,
			ResultMediaUrl:     mediaText,
		})
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return ErrServiceRequestNotFound
			}
			return fmt.Errorf("failed to complete service request: %w", err)
		}
		completed = rec

		if rec.RequestType == store.RequestTypeDiverCleaning || rec.RequestType == store.RequestTypePlaqueMaintenance {
			if err := txStore.UpdateSpiderFrameCleaningStatus(ctx, rec.SpiderFrameID); err != nil {
				return fmt.Errorf("failed to update frame cleaning status: %w", err)
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &completed, nil
}

// UpdateCompanySettingsInput holds optional partial updates for B2B corporate settings.
type UpdateCompanySettingsInput struct {
	MandatoryFramework            *string
	BiodiversityStandard          *string
	ReportingFrequency            *string
	ExportFormat                  *string
	ExternalAuditorDirectAccess   *bool
	AnnualFragmentTarget          *int32
	TargetSROIRatio               *decimal.Decimal
	DefaultPlaqueInscriptionText  *string
	PublicTransparencyFeedEnabled *bool
	SendMonthlyCleaningCert       *bool
}

// UpdateCompanySettings updates corporate ESG reporting and plaque settings for the tenant company.
func (s *Service) UpdateCompanySettings(ctx context.Context, companyID uuid.UUID, in UpdateCompanySettingsInput) (*store.Companies, error) {
	params := store.UpdateCompanySettingsParams{ID: companyID}
	if in.MandatoryFramework != nil {
		params.MandatoryFramework = pgtype.Text{String: strings.TrimSpace(*in.MandatoryFramework), Valid: true}
	}
	if in.BiodiversityStandard != nil {
		params.BiodiversityStandard = pgtype.Text{String: strings.TrimSpace(*in.BiodiversityStandard), Valid: true}
	}
	if in.ReportingFrequency != nil {
		params.ReportingFrequency = pgtype.Text{String: strings.TrimSpace(*in.ReportingFrequency), Valid: true}
	}
	if in.ExportFormat != nil {
		params.ExportFormat = pgtype.Text{String: strings.TrimSpace(*in.ExportFormat), Valid: true}
	}
	if in.ExternalAuditorDirectAccess != nil {
		params.ExternalAuditorDirectAccess = pgtype.Bool{Bool: *in.ExternalAuditorDirectAccess, Valid: true}
	}
	if in.AnnualFragmentTarget != nil {
		params.AnnualFragmentTarget = pgtype.Int4{Int32: *in.AnnualFragmentTarget, Valid: true}
	}
	if in.TargetSROIRatio != nil {
		params.TargetSroiRatio = decimalutil.ToNumeric(*in.TargetSROIRatio)
	}
	if in.DefaultPlaqueInscriptionText != nil {
		params.DefaultPlaqueInscriptionText = pgtype.Text{String: strings.TrimSpace(*in.DefaultPlaqueInscriptionText), Valid: true}
	}
	if in.PublicTransparencyFeedEnabled != nil {
		params.PublicTransparencyFeedEnabled = pgtype.Bool{Bool: *in.PublicTransparencyFeedEnabled, Valid: true}
	}
	if in.SendMonthlyCleaningCert != nil {
		params.SendMonthlyCleaningCert = pgtype.Bool{Bool: *in.SendMonthlyCleaningCert, Valid: true}
	}

	comp, err := s.store.UpdateCompanySettings(ctx, params)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrCompanyNotFound
		}
		return nil, fmt.Errorf("failed to update company settings: %w", err)
	}
	return &comp, nil
}


// ListCompanySurveyRecords returns ecological survey records linked to a corporate partner's spider frames.
func (s *Service) ListCompanySurveyRecords(ctx context.Context, companyID uuid.UUID, limit, offset int32) ([]store.SurveyRecords, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	if offset < 0 {
		offset = 0
	}
	items, err := s.store.ListSurveyRecordsByCompany(ctx, store.ListSurveyRecordsByCompanyParams{
		CompanyID: pgtype.UUID{Bytes: companyID, Valid: true},
		Limit:     limit,
		Offset:    offset,
	})
	if err != nil {
		return nil, err
	}
	if items == nil {
		items = []store.SurveyRecords{}
	}
	return items, nil
}


// CreateB2BPackageInput defines corporate sponsorship package tiers.
type CreateB2BPackageInput struct {
	SKUCode             string
	Name                string
	PackageType         store.B2bPackageType
	CurrencyCode        string
	PriceAmount         decimal.Decimal
	SpiderFramesCount   int32
	CoralFragmentsCount int32
	TreeSeedlingsCount  int32
	IncludesPlaque      bool
	IncludesDashboard   bool
}

// CreateB2BPackage creates a corporate sponsorship package tier.
func (s *Service) CreateB2BPackage(ctx context.Context, in CreateB2BPackageInput) (*store.B2bPackages, error) {
	if in.SKUCode == "" || in.Name == "" {
		return nil, errors.New("sku_code and name are required")
	}
	currency := in.CurrencyCode
	if currency == "" {
		currency = "USD"
	}
	id, _ := uuid.NewV7()
	pkg, err := s.store.CreateB2BPackage(ctx, store.CreateB2BPackageParams{
		ID:                  id,
		SkuCode:             in.SKUCode,
		Name:                in.Name,
		PackageType:         in.PackageType,
		CurrencyCode:        currency,
		PriceAmount:         decimalutil.ToNumeric(in.PriceAmount),
		SpiderFramesCount:   in.SpiderFramesCount,
		CoralFragmentsCount: in.CoralFragmentsCount,
		TreeSeedlingsCount:  in.TreeSeedlingsCount,
		IncludesPlaque:      in.IncludesPlaque,
		IncludesDashboard:   in.IncludesDashboard,
		IsActive:            true,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to create b2b package: %w", err)
	}
	return &pkg, nil
}

// ListCompanyContracts lists sponsorship contracts for a corporate tenant.
func (s *Service) ListCompanyContracts(ctx context.Context, companyID uuid.UUID) ([]store.ListContractsByCompanyIDRow, error) {
	items, err := s.store.ListContractsByCompanyID(ctx, companyID)
	if err != nil {
		return nil, err
	}
	if items == nil {
		items = []store.ListContractsByCompanyIDRow{}
	}
	return items, nil
}

// UpdateContractStatus transitions a corporate contract status (draft, active, expired, cancelled).
func (s *Service) UpdateContractStatus(ctx context.Context, contractID uuid.UUID, status store.ContractStatus) (*store.B2bContracts, error) {
	rec, err := s.store.UpdateB2BContractStatus(ctx, store.UpdateB2BContractStatusParams{
		ID:     contractID,
		Status: status,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, errors.New("contract not found")
		}
		return nil, fmt.Errorf("failed to update contract status: %w", err)
	}
	return &rec, nil
}


// CreateSponsorshipInvoiceInput defines a corporate sponsorship billing invoice payload.
type CreateSponsorshipInvoiceInput struct {
	CompanyID               uuid.UUID
	ContractID              uuid.UUID
	CreatedByMemberID       uuid.UUID
	SponsoredFramesCount    int32
	SponsoredFragmentsCount int32
	CurrencyCode            string
	TotalAmount             decimal.Decimal
	SettlementCurrencyCode  string
	SettlementAmount        decimal.Decimal
	FxRateSnapshot          decimal.Decimal
	PaymentMethod           store.PaymentMethodType
	PaymentProvider         string
	ExternalGatewayRef      string
	InvoicePDFURL           string
	DueDate                 time.Time
}

// CreateSponsorshipInvoice generates a B2B sponsorship invoice with FX settlement snapshot.
func (s *Service) CreateSponsorshipInvoice(ctx context.Context, in CreateSponsorshipInvoiceInput) (*store.B2bSponsorshipInvoices, error) {
	invID, _ := uuid.NewV7()
	currency := in.CurrencyCode
	if currency == "" {
		currency = "USD"
	}
	settleCurr := in.SettlementCurrencyCode
	if settleCurr == "" {
		settleCurr = "IDR"
	}
	fxRate := in.FxRateSnapshot
	if fxRate.LessThanOrEqual(decimal.Zero) {
		fxRate = decimal.NewFromInt(1)
	}
	settleAmt := in.SettlementAmount
	if settleAmt.LessThanOrEqual(decimal.Zero) {
		settleAmt = in.TotalAmount.Mul(fxRate).Round(2)
	}
	provider := in.PaymentProvider
	if provider == "" {
		provider = "bank_transfer"
	}
	dueDate := in.DueDate
	if dueDate.IsZero() {
		dueDate = time.Now().UTC().AddDate(0, 0, 14)
	}
	invNum := fmt.Sprintf("INV-B2B-%s-%s", time.Now().UTC().Format("20060102"), strings.ToUpper(invID.String()[:6]))

	rec, err := s.store.CreateB2BSponsorshipInvoice(ctx, store.CreateB2BSponsorshipInvoiceParams{
		ID:                      invID,
		InvoiceNumber:           invNum,
		CompanyID:               in.CompanyID,
		ContractID:              in.ContractID,
		CreatedByMemberID:       in.CreatedByMemberID,
		SponsoredFramesCount:    in.SponsoredFramesCount,
		SponsoredFragmentsCount: in.SponsoredFragmentsCount,
		CurrencyCode:            currency,
		TotalAmount:             decimalutil.ToNumeric(in.TotalAmount),
		SettlementCurrencyCode:  settleCurr,
		SettlementAmount:        decimalutil.ToNumeric(settleAmt),
		FxRateSnapshot:          decimalutil.ToNumeric(fxRate),
		PaymentMethod:           in.PaymentMethod,
		PaymentProvider:         provider,
		Status:                  store.PaymentStatusPending,
		ExternalGatewayRef:      pgtype.Text{String: in.ExternalGatewayRef, Valid: in.ExternalGatewayRef != ""},
		InvoicePdfUrl:           pgtype.Text{String: in.InvoicePDFURL, Valid: in.InvoicePDFURL != ""},
		PaymentProofUrl:         pgtype.Text{Valid: false},
		DueDate:                 pgtype.Date{Time: dueDate, Valid: true},
	})
	if err != nil {
		return nil, fmt.Errorf("failed to create sponsorship invoice: %w", err)
	}
	return &rec, nil
}

// ListCompanyInvoices lists all sponsorship invoices for a company.
func (s *Service) ListCompanyInvoices(ctx context.Context, companyID uuid.UUID) ([]store.B2bSponsorshipInvoices, error) {
	items, err := s.store.ListB2BSponsorshipInvoicesByCompany(ctx, companyID)
	if err != nil {
		return nil, err
	}
	if items == nil {
		items = []store.B2bSponsorshipInvoices{}
	}
	return items, nil
}

// MarkInvoicePaid marks a B2B sponsorship invoice as paid and links provisioned spider frames to the company.
func (s *Service) MarkInvoicePaid(ctx context.Context, invoiceID uuid.UUID, paymentProofURL, externalRef string, frameIDs []uuid.UUID) (*store.B2bSponsorshipInvoices, error) {
	var updated store.B2bSponsorshipInvoices
	err := database.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		txStore := store.New(tx)
		rec, err := txStore.MarkB2BInvoicePaid(ctx, store.MarkB2BInvoicePaidParams{
			ID:                 invoiceID,
			PaymentProofUrl:    pgtype.Text{String: strings.TrimSpace(paymentProofURL), Valid: strings.TrimSpace(paymentProofURL) != ""},
			ExternalGatewayRef: pgtype.Text{String: strings.TrimSpace(externalRef), Valid: strings.TrimSpace(externalRef) != ""},
		})
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return errors.New("invoice not found")
			}
			return fmt.Errorf("failed to mark invoice paid: %w", err)
		}
		updated = rec

		for _, fid := range frameIDs {
			if fid == uuid.Nil {
				continue
			}
			if err := txStore.LinkSpiderFrameToCompanyInvoice(ctx, store.LinkSpiderFrameToCompanyInvoiceParams{
				ID:                   fid,
				CompanyID:            pgtype.UUID{Bytes: rec.CompanyID, Valid: true},
				SponsorshipInvoiceID: pgtype.UUID{Bytes: rec.ID, Valid: true},
			}); err != nil {
				return fmt.Errorf("failed to link frame %s to invoice: %w", fid, err)
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &updated, nil
}


// CreateCorporatePRAssetInput defines payload for publishing a corporate PR/media asset.
type CreateCorporatePRAssetInput struct {
	CompanyID     uuid.UUID
	SpiderFrameID *uuid.UUID
	AssetCategory string
	Title         string
	FileFormat    string
	FileURL       string
}

// CreateCorporatePRAsset adds a PR media asset (e.g., 3D plaque render, press deck, badge) for a company.
func (s *Service) CreateCorporatePRAsset(ctx context.Context, in CreateCorporatePRAssetInput) (*store.CorporatePrAssets, error) {
	if in.AssetCategory == "" || in.Title == "" || in.FileFormat == "" || in.FileURL == "" {
		return nil, errors.New("asset_category, title, file_format, and file_url are required")
	}
	id, _ := uuid.NewV7()
	var frameID pgtype.UUID
	if in.SpiderFrameID != nil {
		frameID = pgtype.UUID{Bytes: *in.SpiderFrameID, Valid: true}
	}
	rec, err := s.store.CreateCorporatePRAsset(ctx, store.CreateCorporatePRAssetParams{
		ID:            id,
		CompanyID:     in.CompanyID,
		SpiderFrameID: frameID,
		AssetCategory: in.AssetCategory,
		Title:         in.Title,
		FileFormat:    in.FileFormat,
		FileUrl:       in.FileURL,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to create corporate PR asset: %w", err)
	}
	return &rec, nil
}

// UpdateFramePlaqueInput defines laser-engraved subsea plaque customization fields.
type UpdateFramePlaqueInput struct {
	PlaqueInscriptionText *string
	PlaqueMaterial        *string
	PlaqueDimensions      *string
	Plaque3DPreviewURL    *string
}

// UpdateFramePlaque updates plaque engraving text and metadata for a company-owned spider frame.
func (s *Service) UpdateFramePlaque(ctx context.Context, companyID, frameID uuid.UUID, in UpdateFramePlaqueInput) (*store.SpiderFrames, error) {
	params := store.UpdateSpiderFramePlaqueParams{
		ID:        frameID,
		CompanyID: pgtype.UUID{Bytes: companyID, Valid: true},
	}
	if in.PlaqueInscriptionText != nil {
		params.PlaqueInscriptionText = pgtype.Text{String: strings.TrimSpace(*in.PlaqueInscriptionText), Valid: true}
	}
	if in.PlaqueMaterial != nil {
		params.PlaqueMaterial = pgtype.Text{String: strings.TrimSpace(*in.PlaqueMaterial), Valid: true}
	}
	if in.PlaqueDimensions != nil {
		params.PlaqueDimensions = pgtype.Text{String: strings.TrimSpace(*in.PlaqueDimensions), Valid: true}
	}
	if in.Plaque3DPreviewURL != nil {
		params.Plaque3dPreviewUrl = pgtype.Text{String: strings.TrimSpace(*in.Plaque3DPreviewURL), Valid: true}
	}

	frame, err := s.store.UpdateSpiderFramePlaque(ctx, params)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrFrameNotOwnedByCompany
		}
		return nil, fmt.Errorf("failed to update spider frame plaque: %w", err)
	}
	return &frame, nil
}

// UpdateESGAuditReportStatus transitions auditor_status on an ESG audit report (and optionally stores visual_annex_zip_url).
func (s *Service) UpdateESGAuditReportStatus(ctx context.Context, reportID uuid.UUID, status store.ReportAuditStatus, visualAnnexZipURL string) (*store.EsgAuditReports, error) {
	rec, err := s.store.UpdateESGAuditReportStatus(ctx, store.UpdateESGAuditReportStatusParams{
		ID:                reportID,
		AuditorStatus:     status,
		VisualAnnexZipUrl: pgtype.Text{String: strings.TrimSpace(visualAnnexZipURL), Valid: strings.TrimSpace(visualAnnexZipURL) != ""},
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrReportNotFound
		}
		return nil, fmt.Errorf("failed to update ESG report status: %w", err)
	}
	return &rec, nil
}
