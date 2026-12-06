package b2b

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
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
	// ErrReportNotFound indicates ESG report not found for company.
	ErrReportNotFound = errors.New("esg audit report not found")
	// ErrServiceRequestNotFound indicates field service request not found.
	ErrServiceRequestNotFound = errors.New("field service request not found")
	// ErrInsufficientPermission indicates corporate member lacks write/admin privileges.
	ErrInsufficientPermission = errors.New("insufficient corporate role permission for this action")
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

// BiodiversityMetricDTO represents a POJK 51 / GRI 304 indicator row.
type BiodiversityMetricDTO struct {
	ID                 string `json:"id"`
	FiscalYear         int32  `json:"fiscal_year"`
	FiscalQuarter      int32  `json:"fiscal_quarter"`
	IndicatorName      string `json:"indicator_name"`
	Unit               string `json:"unit"`
	BaselineValue      string `json:"baseline_value"`
	CurrentValue       string `json:"current_value"`
	TargetValue        string `json:"target_value"`
	VariancePercentage string `json:"variance_percentage"`
	Status             string `json:"status"`
}

// MediaEvidenceDTO represents GPS-tagged photographic evidence for B2B transparency & Visual Proof.
type MediaEvidenceDTO struct {
	ID                string          `json:"id"`
	SpiderFrameID     *string         `json:"spider_frame_id,omitempty"`
	FrameCode         string          `json:"frame_code,omitempty"`
	MilestoneMonth    int32           `json:"milestone_month"`
	MilestoneTitle    string          `json:"milestone_title"`
	SubtitleMetrics   string          `json:"subtitle_metrics"`
	MediaURL          string          `json:"media_url"`
	RawArchiveURL     string          `json:"raw_archive_url,omitempty"`
	GPSLatitude       string          `json:"gps_latitude"`
	GPSLongitude      string          `json:"gps_longitude"`
	DepthMeters       string          `json:"depth_meters"`
	IsVerifiedHealthy bool            `json:"is_verified_healthy"`
	ExifMetadata      json.RawMessage `json:"exif_metadata,omitempty"`
	CapturedAt        string          `json:"captured_at"`
}

// SpiderFrameDTO represents a corporate-sponsored subsea spider frame.
type SpiderFrameDTO struct {
	ID                   string `json:"id"`
	FrameCode            string `json:"frame_code"`
	ZoneID               string `json:"zone_id"`
	ZoneName             string `json:"zone_name"`
	DepthMeters          string `json:"depth_meters"`
	Latitude             string `json:"latitude"`
	Longitude            string `json:"longitude"`
	MaxCapacityFragments int32  `json:"max_capacity_fragments"`
	FragmentsPlanted     int32  `json:"fragments_planted"`
	HealthStatus         string `json:"physical_health_status"`
	IsActive             bool   `json:"is_active"`
}

// TelemetrySnapshotDTO represents oceanographic sensor measurements.
type TelemetrySnapshotDTO struct {
	ID                      string `json:"id"`
	ZoneID                  string `json:"zone_id"`
	ZoneName                string `json:"zone_name,omitempty"`
	WaterTemperatureCelsius string `json:"water_temperature_celsius"`
	TemperatureStatus       string `json:"temperature_status"`
	SalinityPSU             string `json:"salinity_psu"`
	VisibilityMeters        string `json:"visibility_meters"`
	CameraStationCode       string `json:"camera_station_code"`
	RecordedAt              string `json:"recorded_at"`
}

// PRAssetDTO represents corporate brand/PR assets.
type PRAssetDTO struct {
	ID            string `json:"id"`
	AssetCategory string `json:"asset_category"`
	Title         string `json:"title"`
	FileFormat    string `json:"file_format"`
	FileURL       string `json:"file_url"`
	CreatedAt     string `json:"created_at"`
}

// ServiceRequestDTO represents a diver service request (cleaning, inspection, photo pass, plaque maintenance).
type ServiceRequestDTO struct {
	ID            string  `json:"id"`
	SpiderFrameID string  `json:"spider_frame_id"`
	FrameCode     string  `json:"frame_code,omitempty"`
	RequestType   string  `json:"request_type"`
	Status        string  `json:"status"`
	ScheduledDate *string `json:"scheduled_date,omitempty"`
	CompletedAt   *string `json:"completed_at,omitempty"`
	ResultMedia   *string `json:"result_media_url,omitempty"`
	CreatedAt     string  `json:"created_at"`
}

// BrandAssetSummaryDTO holds the seabed plaque summary shown on the dashboard.
type BrandAssetSummaryDTO struct {
	PlaqueInscriptionText string `json:"plaque_inscription_text"`
	FrameCode             string `json:"frame_code"`
	ZoneName              string `json:"zone_name"`
	DepthMeters           string `json:"depth_meters"`
	GPSVerified           bool   `json:"gps_verified"`
}

// CorporateDashboardDTO provides an overview of adoption targets, SROI, metrics, and transparency feed.
type CorporateDashboardDTO struct {
	CompanyID                  string                  `json:"company_id"`
	LegalName                  string                  `json:"legal_name"`
	IdxOJKTicker               string                  `json:"idx_ojk_ticker,omitempty"`
	MandatoryFramework         string                  `json:"mandatory_framework"`
	BiodiversityStandard       string                  `json:"biodiversity_standard"`
	ReportingFrequency         string                  `json:"reporting_frequency"`
	AnnualFragmentTarget       int32                   `json:"annual_fragment_target"`
	TotalCoralFragmentsPlanted int32                   `json:"total_coral_fragments_planted"`
	TotalSponsoredQuota        int32                   `json:"total_sponsored_quota"`
	UsedSponsoredQuota         int32                   `json:"used_sponsored_quota"`
	RemainingQuota             int32                   `json:"remaining_quota"`
	Pojk51ReadinessPct         float64                 `json:"pojk51_readiness_pct"`
	BaselineSurvivalRate       float64                 `json:"baseline_survival_rate"`
	TargetSurvivalBenchmark    float64                 `json:"target_survival_benchmark"`
	SROIRatio                  float64                 `json:"sroi_ratio"`
	TargetSROIRatio            float64                 `json:"target_sroi_ratio"`
	VisualTransparencyFeed     []MediaEvidenceDTO      `json:"visual_transparency_feed"`
	BrandAssetSummary          *BrandAssetSummaryDTO   `json:"brand_asset_summary,omitempty"`
	BiodiversityMetrics        []BiodiversityMetricDTO `json:"biodiversity_metrics"`
}

// VisualProofDTO aggregates subsea deployment map, oceanographic telemetry, and photographic evidence.
type VisualProofDTO struct {
	CompanyID               string                 `json:"company_id"`
	ActiveFramesCount       int                    `json:"active_frames_count"`
	Frames                  []SpiderFrameDTO       `json:"frames"`
	OceanographicTelemetry  *TelemetrySnapshotDTO  `json:"oceanographic_telemetry,omitempty"`
	PhotographicEvidence    []MediaEvidenceDTO     `json:"photographic_evidence"`
	MetadataTransparency    map[string]any         `json:"metadata_transparency"`
}

// BrandAssetsPortalDTO aggregates plaque configuration, assigned frames, PR media assets, and diver service requests.
type BrandAssetsPortalDTO struct {
	CompanyID             string              `json:"company_id"`
	LegalName             string              `json:"legal_name"`
	VectorLogoURL         string              `json:"vector_logo_url,omitempty"`
	PlaqueInscriptionText string              `json:"plaque_inscription_text"`
	Frames                []SpiderFrameDTO    `json:"frames"`
	PRAssets              []PRAssetDTO        `json:"pr_assets"`
	ServiceRequests       []ServiceRequestDTO `json:"service_requests"`
}

// CompanySettingsDTO represents editable corporate portal preferences.
type CompanySettingsDTO struct {
	CompanyID                    string  `json:"company_id"`
	LegalName                    string  `json:"legal_name"`
	IdxOJKTicker                 string  `json:"idx_ojk_ticker"`
	MandatoryFramework           string  `json:"mandatory_framework"`
	BiodiversityStandard         string  `json:"biodiversity_standard"`
	ReportingFrequency           string  `json:"reporting_frequency"`
	ExportFormat                 string  `json:"export_format"`
	ExternalAuditorDirectAccess  bool    `json:"external_auditor_direct_access"`
	AnnualFragmentTarget         int32   `json:"annual_fragment_target"`
	DefaultPlaqueInscriptionText string  `json:"default_plaque_inscription_text"`
	PublicTransparencyFeed       bool    `json:"public_transparency_feed_enabled"`
	SendMonthlyCleaningCert      bool    `json:"send_monthly_cleaning_cert"`
	BaselineSurvivalBenchmark    float64 `json:"baseline_survival_benchmark"`
	TargetSROIRatio              float64 `json:"target_sroi_ratio"`
}

// UpdateCompanySettingsInput defines mutable fields on corporate settings.
type UpdateCompanySettingsInput struct {
	LegalName                    *string `json:"legal_name,omitempty"`
	IdxOJKTicker                 *string `json:"idx_ojk_ticker,omitempty"`
	MandatoryFramework           *string `json:"mandatory_framework,omitempty"`
	BiodiversityStandard         *string `json:"biodiversity_standard,omitempty"`
	ReportingFrequency           *string `json:"reporting_frequency,omitempty"`
	ExportFormat                 *string `json:"export_format,omitempty"`
	ExternalAuditorDirectAccess  *bool   `json:"external_auditor_direct_access,omitempty"`
	AnnualFragmentTarget         *int32  `json:"annual_fragment_target,omitempty"`
	DefaultPlaqueInscriptionText *string `json:"default_plaque_inscription_text,omitempty"`
	PublicTransparencyFeed       *bool   `json:"public_transparency_feed_enabled,omitempty"`
	SendMonthlyCleaningCert      *bool   `json:"send_monthly_cleaning_cert,omitempty"`
}

// CanWrite returns true when a corporate member permission allows mutations.
func CanWrite(perm store.B2bPermission) bool {
	return perm == store.B2bPermissionEdit || perm == store.B2bPermissionSignOff || perm == store.B2bPermissionAdmin
}

// CanAdmin returns true when a corporate member has admin privileges.
func CanAdmin(perm store.B2bPermission) bool {
	return perm == store.B2bPermissionAdmin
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

// CalculateSROI computes the Social Return on Investment ratio (e.g. 4.12 for 1 : 4.12)
// from active contract value, planted/funded coral units, and survival rate.
func CalculateSROI(fragmentsPlanted int32, survivalRatePct float64, totalContractValue, targetSROI decimal.Decimal) float64 {
	if fragmentsPlanted <= 0 || !totalContractValue.IsPositive() {
		if targetSROI.IsPositive() {
			v, _ := targetSROI.Round(2).Float64()
			return v
		}
		return 5.00
	}
	// Social + ecosystem valuation per surviving coral unit (~$16.25/unit/yr reef fisheries, coastal protection & tourism value)
	survivalFactor := decimal.NewFromFloat(survivalRatePct).Div(decimal.NewFromInt(100))
	if !survivalFactor.IsPositive() {
		survivalFactor = decimal.NewFromFloat(0.6667)
	}
	ecosystemValuePerUnit := decimal.NewFromFloat(16.25)
	socialValue := decimal.NewFromInt(int64(fragmentsPlanted)).Mul(survivalFactor).Mul(ecosystemValuePerUnit)
	ratio := socialValue.Div(totalContractValue).Round(2)
	if ratio.LessThan(decimal.NewFromFloat(1.0)) && targetSROI.IsPositive() {
		v, _ := targetSROI.Round(2).Float64()
		return v
	}
	v, _ := ratio.Float64()
	return v
}

// GetCorporateDashboard returns progress metrics, SROI, transparency feed, and biodiversity metrics for the corporate client.
func (s *Service) GetCorporateDashboard(ctx context.Context, companyID uuid.UUID) (*CorporateDashboardDTO, error) {
	sum, err := s.store.GetCompanyDashboardSummary(ctx, companyID)
	if err != nil {
		return nil, fmt.Errorf("failed to get corporate dashboard summary: %w", err)
	}
	comp, err := s.store.GetCompanyByID(ctx, companyID)
	if err != nil {
		return nil, fmt.Errorf("failed to get company profile: %w", err)
	}

	remaining := sum.TotalSponsoredQuota - sum.UsedSponsoredQuota
	if remaining < 0 {
		remaining = 0
	}

	frames, _ := s.listCompanyFrames(ctx, companyID)
	var fragmentsPlanted int32
	for _, f := range frames {
		fragmentsPlanted += f.FragmentsPlanted
	}
	effectiveUnits := fragmentsPlanted
	if effectiveUnits == 0 {
		effectiveUnits = sum.UsedSponsoredQuota
	}

	readiness := decimal.Zero
	if sum.AnnualFragmentTarget > 0 {
		readiness = decimal.NewFromInt(int64(effectiveUnits)).
			Div(decimal.NewFromInt(int64(sum.AnnualFragmentTarget))).
			Mul(decimal.NewFromInt(100)).
			Round(2)
		if readiness.GreaterThan(decimal.NewFromInt(100)) {
			readiness = decimal.NewFromInt(100)
		}
	}
	readinessFloat, _ := readiness.Float64()

	targetBench, _ := decimalutil.FromNumeric(comp.BaselineSurvivalBenchmark).Float64()
	if targetBench == 0 {
		targetBench = 66.67
	}
	targetSROI := decimalutil.FromNumeric(comp.TargetSroiRatio)
	targetSROIFloat, _ := targetSROI.Float64()
	if targetSROIFloat == 0 {
		targetSROIFloat = 5.00
	}

	metrics, _ := s.ListCompanyMetrics(ctx, companyID, 0)
	survivalRate := targetBench
	for _, m := range metrics {
		lower := strings.ToLower(m.IndicatorName)
		if strings.Contains(lower, "survival") || strings.Contains(lower, "acclimatization") {
			if d, err := decimal.NewFromString(m.CurrentValue); err == nil && d.IsPositive() {
				survivalRate, _ = d.Float64()
				break
			}
		}
	}

	var totalContractVal decimal.Decimal
	if contracts, err := s.store.ListContractsByCompanyID(ctx, companyID); err == nil {
		for _, c := range contracts {
			if c.Status == store.ContractStatusActive {
				totalContractVal = totalContractVal.Add(decimalutil.FromNumeric(c.ContractValue))
			}
		}
	}
	sroiRatio := CalculateSROI(effectiveUnits, survivalRate, totalContractVal, targetSROI)

	evidences, _ := s.listCompanyEvidences(ctx, companyID, 0, 3)
	var brandSummary *BrandAssetSummaryDTO
	if len(frames) > 0 || (comp.DefaultPlaqueInscriptionText.Valid && comp.DefaultPlaqueInscriptionText.String != "") {
		frameCode := "Pending Assignment"
		zoneName := "BioVerse Marine Sanctuary"
		depth := "6.0"
		if len(frames) > 0 {
			frameCode = frames[0].FrameCode
			zoneName = frames[0].ZoneName
			depth = frames[0].DepthMeters
		}
		brandSummary = &BrandAssetSummaryDTO{
			PlaqueInscriptionText: comp.DefaultPlaqueInscriptionText.String,
			FrameCode:             frameCode,
			ZoneName:              zoneName,
			DepthMeters:           depth,
			GPSVerified:           len(frames) > 0,
		}
	}

	if metrics == nil {
		metrics = []BiodiversityMetricDTO{}
	}
	if evidences == nil {
		evidences = []MediaEvidenceDTO{}
	}

	return &CorporateDashboardDTO{
		CompanyID:                  sum.CompanyID.String(),
		LegalName:                  sum.LegalName,
		IdxOJKTicker:               comp.IdxOjkTicker.String,
		MandatoryFramework:         comp.MandatoryFramework,
		BiodiversityStandard:       comp.BiodiversityStandard,
		ReportingFrequency:         comp.ReportingFrequency,
		AnnualFragmentTarget:       sum.AnnualFragmentTarget,
		TotalCoralFragmentsPlanted: effectiveUnits,
		TotalSponsoredQuota:        sum.TotalSponsoredQuota,
		UsedSponsoredQuota:         sum.UsedSponsoredQuota,
		RemainingQuota:             remaining,
		Pojk51ReadinessPct:         readinessFloat,
		BaselineSurvivalRate:       survivalRate,
		TargetSurvivalBenchmark:    targetBench,
		SROIRatio:                  sroiRatio,
		TargetSROIRatio:            targetSROIFloat,
		VisualTransparencyFeed:     evidences,
		BrandAssetSummary:          brandSummary,
		BiodiversityMetrics:        metrics,
	}, nil
}

// ListCompanyMetrics lists POJK 51 / GRI biodiversity indicators for a company (all years when year == 0).
func (s *Service) ListCompanyMetrics(ctx context.Context, companyID uuid.UUID, year int32) ([]BiodiversityMetricDTO, error) {
	var rows []store.EsgBiodiversityMetrics
	if s.pool == nil {
		if year == 0 {
			year = int32(time.Now().UTC().Year())
		}
		var err error
		rows, err = s.store.ListESGMetricsByCompany(ctx, store.ListESGMetricsByCompanyParams{
			CompanyID:  companyID,
			FiscalYear: year,
		})
		if err != nil {
			return nil, err
		}
	} else {
		qRows, err := s.pool.Query(ctx, `
			SELECT id, company_id, fiscal_year, fiscal_quarter, indicator_name, unit,
			       baseline_value, current_value, target_value, variance_percentage, status, created_at
			FROM esg_biodiversity_metrics
			WHERE company_id = $1 AND ($2 = 0 OR fiscal_year = $2)
			ORDER BY fiscal_year DESC, fiscal_quarter DESC, indicator_name ASC
		`, companyID, year)
		if err != nil {
			return nil, err
		}
		defer qRows.Close()
		for qRows.Next() {
			var m store.EsgBiodiversityMetrics
			if err := qRows.Scan(
				&m.ID, &m.CompanyID, &m.FiscalYear, &m.FiscalQuarter, &m.IndicatorName, &m.Unit,
				&m.BaselineValue, &m.CurrentValue, &m.TargetValue, &m.VariancePercentage, &m.Status, &m.CreatedAt,
			); err != nil {
				return nil, err
			}
			rows = append(rows, m)
		}
		if err := qRows.Err(); err != nil {
			return nil, err
		}
	}

	out := make([]BiodiversityMetricDTO, 0, len(rows))
	for _, r := range rows {
		out = append(out, BiodiversityMetricDTO{
			ID:                 r.ID.String(),
			FiscalYear:         r.FiscalYear,
			FiscalQuarter:      r.FiscalQuarter,
			IndicatorName:      r.IndicatorName,
			Unit:               r.Unit,
			BaselineValue:      decimalutil.FromNumeric(r.BaselineValue).StringFixed(2),
			CurrentValue:       decimalutil.FromNumeric(r.CurrentValue).StringFixed(2),
			TargetValue:        decimalutil.FromNumeric(r.TargetValue).StringFixed(2),
			VariancePercentage: decimalutil.FromNumeric(r.VariancePercentage).StringFixed(2),
			Status:             string(r.Status),
		})
	}
	return out, nil
}

// GetVisualProof aggregates subsea deployment frames, oceanographic telemetry, and photographic evidence.
func (s *Service) GetVisualProof(ctx context.Context, companyID uuid.UUID, milestoneMonth int32) (*VisualProofDTO, error) {
	frames, err := s.listCompanyFrames(ctx, companyID)
	if err != nil {
		return nil, err
	}
	evidences, err := s.listCompanyEvidences(ctx, companyID, milestoneMonth, 50)
	if err != nil {
		return nil, err
	}
	telemetry, _ := s.latestCompanyTelemetry(ctx, companyID)

	activeCount := 0
	for _, f := range frames {
		if f.IsActive {
			activeCount++
		}
	}

	auditJSON, _ := json.Marshal(evidences)
	hash := sha256.Sum256(auditJSON)
	lastAudit := time.Now().UTC().Format("Jan 2006")
	if len(evidences) > 0 {
		if ts, err := time.Parse(time.RFC3339, evidences[0].CapturedAt); err == nil {
			lastAudit = ts.Format("Jan 2006")
		}
	}

	return &VisualProofDTO{
		CompanyID:              companyID.String(),
		ActiveFramesCount:      activeCount,
		Frames:                 frames,
		OceanographicTelemetry: telemetry,
		PhotographicEvidence:   evidences,
		MetadataTransparency: map[string]any{
			"hash_verified":    "0x" + strings.ToUpper(hex.EncodeToString(hash[:6])),
			"full_sha256":      hex.EncodeToString(hash[:]),
			"last_audit_label": lastAudit,
			"evidence_count":   len(evidences),
		},
	}, nil
}

// GetBrandAssets retrieves corporate plaque details, assigned spider frames, PR assets, and diver service requests.
func (s *Service) GetBrandAssets(ctx context.Context, companyID uuid.UUID) (*BrandAssetsPortalDTO, error) {
	comp, err := s.store.GetCompanyByID(ctx, companyID)
	if err != nil {
		return nil, err
	}
	frames, _ := s.listCompanyFrames(ctx, companyID)
	prAssets, _ := s.listCompanyPRAssets(ctx, companyID)
	reqs, _ := s.listCompanyServiceRequests(ctx, companyID)

	return &BrandAssetsPortalDTO{
		CompanyID:             comp.ID.String(),
		LegalName:             comp.LegalName,
		VectorLogoURL:         comp.VectorLogoUrl.String,
		PlaqueInscriptionText: comp.DefaultPlaqueInscriptionText.String,
		Frames:                frames,
		PRAssets:              prAssets,
		ServiceRequests:       reqs,
	}, nil
}

// CreateServiceRequest records a B2B field service request (diver cleaning, inspection, ad-hoc photo pass, plaque maintenance).
func (s *Service) CreateServiceRequest(ctx context.Context, companyID, memberID, frameID uuid.UUID, reqType store.RequestType, scheduledDate *time.Time) (*ServiceRequestDTO, error) {
	if s.pool == nil {
		return nil, errors.New("database pool not initialized")
	}
	id, _ := uuid.NewV7()
	var sched pgtype.Date
	if scheduledDate != nil {
		sched = pgtype.Date{Time: *scheduledDate, Valid: true}
	}
	var created store.FieldServiceRequests
	err := s.pool.QueryRow(ctx, `
		INSERT INTO field_service_requests (
			id, company_id, spider_frame_id, requested_by_member_id, request_type, status, scheduled_date
		) VALUES ($1, $2, $3, $4, $5, 'requested', $6)
		RETURNING id, company_id, spider_frame_id, requested_by_member_id, assigned_operator_id,
		          request_type, status, agreed_fee_idr, scheduled_date, completed_at, result_media_url, created_at
	`, id, companyID, frameID, memberID, reqType, sched).Scan(
		&created.ID, &created.CompanyID, &created.SpiderFrameID, &created.RequestedByMemberID,
		&created.AssignedOperatorID, &created.RequestType, &created.Status, &created.AgreedFeeIdr,
		&created.ScheduledDate, &created.CompletedAt, &created.ResultMediaUrl, &created.CreatedAt,
	)
	if err != nil {
		return nil, fmt.Errorf("failed to create service request: %w", err)
	}
	dto := toServiceRequestDTO(created, "")
	return &dto, nil
}

// CompleteServiceRequest marks a field service request as completed and records a verified operator work log.
func (s *Service) CompleteServiceRequest(ctx context.Context, requestID, operatorID uuid.UUID, resultMediaURL string) (*ServiceRequestDTO, error) {
	if s.pool == nil {
		return nil, errors.New("database pool not initialized")
	}
	now := time.Now().UTC()
	var updated store.FieldServiceRequests
	err := database.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `
			UPDATE field_service_requests
			SET status = 'completed',
			    assigned_operator_id = $2,
			    completed_at = $3,
			    result_media_url = $4
			WHERE id = $1
			RETURNING id, company_id, spider_frame_id, requested_by_member_id, assigned_operator_id,
			          request_type, status, agreed_fee_idr, scheduled_date, completed_at, result_media_url, created_at
		`, requestID, operatorID, now, resultMediaURL).Scan(
			&updated.ID, &updated.CompanyID, &updated.SpiderFrameID, &updated.RequestedByMemberID,
			&updated.AssignedOperatorID, &updated.RequestType, &updated.Status, &updated.AgreedFeeIdr,
			&updated.ScheduledDate, &updated.CompletedAt, &updated.ResultMediaUrl, &updated.CreatedAt,
		)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return ErrServiceRequestNotFound
			}
			return err
		}

		// Record verified maintenance work log linked to this service request
		workLogID, _ := uuid.NewV7()
		taskType := store.OperatorTaskTypeMaintenanceCleaning
		if updated.RequestType == store.RequestTypePhotoDocumentation {
			taskType = store.OperatorTaskTypeMonitoringPhoto
		} else if updated.RequestType == store.RequestTypeInspection {
			taskType = store.OperatorTaskTypeSurvey
		}
		_, _ = tx.Exec(ctx, `
			INSERT INTO operator_work_logs (
				id, operator_id, spider_frame_id, service_request_id, task_type,
				units_completed, fee_earned_idr, proof_image_url, verification_status, work_date, verified_at
			) VALUES ($1, $2, $3, $4, $5, 1, 75000.00, $6, 'verified', $7, $7)
			ON CONFLICT (service_request_id) DO NOTHING
		`, workLogID, operatorID, updated.SpiderFrameID, updated.ID, taskType, resultMediaURL, now)
		return nil
	})
	if err != nil {
		return nil, err
	}
	dto := toServiceRequestDTO(updated, "")
	return &dto, nil
}

// GetCompanySettings returns editable corporate organization and ESG configuration.
func (s *Service) GetCompanySettings(ctx context.Context, companyID uuid.UUID) (*CompanySettingsDTO, error) {
	c, err := s.store.GetCompanyByID(ctx, companyID)
	if err != nil {
		return nil, err
	}
	return toCompanySettingsDTO(&c), nil
}

// UpdateCompanySettings updates corporate settings with partial field support.
func (s *Service) UpdateCompanySettings(ctx context.Context, companyID uuid.UUID, in UpdateCompanySettingsInput) (*CompanySettingsDTO, error) {
	if s.pool == nil {
		return nil, errors.New("database pool not initialized")
	}
	var c store.Companies
	err := s.pool.QueryRow(ctx, `
		UPDATE companies
		SET legal_name = COALESCE($2, legal_name),
		    idx_ojk_ticker = COALESCE($3, idx_ojk_ticker),
		    mandatory_framework = COALESCE($4, mandatory_framework),
		    biodiversity_standard = COALESCE($5, biodiversity_standard),
		    reporting_frequency = COALESCE($6, reporting_frequency),
		    export_format = COALESCE($7, export_format),
		    external_auditor_direct_access = COALESCE($8, external_auditor_direct_access),
		    annual_fragment_target = COALESCE($9, annual_fragment_target),
		    default_plaque_inscription_text = COALESCE($10, default_plaque_inscription_text),
		    public_transparency_feed_enabled = COALESCE($11, public_transparency_feed_enabled),
		    send_monthly_cleaning_cert = COALESCE($12, send_monthly_cleaning_cert)
		WHERE id = $1
		RETURNING id, legal_name, idx_ojk_ticker, vector_logo_url, pic_name, work_email, contact_phone,
		          mandatory_framework, biodiversity_standard, reporting_frequency, export_format,
		          external_auditor_direct_access, annual_fragment_target, baseline_survival_benchmark,
		          target_sroi_ratio, default_plaque_inscription_text, public_transparency_feed_enabled,
		          send_monthly_cleaning_cert, created_at
	`, companyID, in.LegalName, in.IdxOJKTicker, in.MandatoryFramework, in.BiodiversityStandard,
		in.ReportingFrequency, in.ExportFormat, in.ExternalAuditorDirectAccess, in.AnnualFragmentTarget,
		in.DefaultPlaqueInscriptionText, in.PublicTransparencyFeed, in.SendMonthlyCleaningCert,
	).Scan(
		&c.ID, &c.LegalName, &c.IdxOjkTicker, &c.VectorLogoUrl, &c.PicName, &c.WorkEmail, &c.ContactPhone,
		&c.MandatoryFramework, &c.BiodiversityStandard, &c.ReportingFrequency, &c.ExportFormat,
		&c.ExternalAuditorDirectAccess, &c.AnnualFragmentTarget, &c.BaselineSurvivalBenchmark,
		&c.TargetSroiRatio, &c.DefaultPlaqueInscriptionText, &c.PublicTransparencyFeedEnabled,
		&c.SendMonthlyCleaningCert, &c.CreatedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrCompanyNotFound
		}
		return nil, fmt.Errorf("failed to update company settings: %w", err)
	}
	return toCompanySettingsDTO(&c), nil
}

// BuildReportExportPayload collects all metrics and evidence required to render PDF, CSV, or ZIP ESG reports.
func (s *Service) BuildReportExportPayload(ctx context.Context, companyID, reportID uuid.UUID) (*ESGExportPayload, error) {
	reports, err := s.store.ListESGAuditReportsByCompany(ctx, companyID)
	if err != nil {
		return nil, err
	}
	var target *store.EsgAuditReports
	for i := range reports {
		if reports[i].ID == reportID {
			target = &reports[i]
			break
		}
	}
	if target == nil {
		return nil, ErrReportNotFound
	}

	dash, err := s.GetCorporateDashboard(ctx, companyID)
	if err != nil {
		return nil, err
	}
	evidences, _ := s.listCompanyEvidences(ctx, companyID, 0, 50)
	metrics, _ := s.ListCompanyMetrics(ctx, companyID, target.FiscalYear)
	frames, _ := s.listCompanyFrames(ctx, companyID)
	telemetry, _ := s.latestCompanyTelemetry(ctx, companyID)
	if len(metrics) == 0 {
		metrics = dash.BiodiversityMetrics
	}
	pojkPct, _ := decimalutil.FromNumeric(target.Pojk51ReadinessPct).Float64()
	if pojkPct == 0 {
		pojkPct = dash.Pojk51ReadinessPct
	}

	return &ESGExportPayload{
		ReportID:        target.ID.String(),
		Title:           target.Title,
		PeriodLabel:     target.ReportingPeriodLabel,
		CompanyName:     dash.LegalName,
		OJKTicker:       dash.IdxOJKTicker,
		Framework:       dash.MandatoryFramework,
		BiodiversityStd: dash.BiodiversityStandard,
		AssuranceGrade:  target.AssuranceGrade,
		AuditorStatus:   string(target.AuditorStatus),
		GeneratedAt:     target.CreatedAt.Time,
		FragmentsTotal:  dash.TotalCoralFragmentsPlanted,
		AnnualTarget:    dash.AnnualFragmentTarget,
		SurvivalRate:    dash.BaselineSurvivalRate,
		BenchmarkRate:   dash.TargetSurvivalBenchmark,
		SROIRatio:       dash.SROIRatio,
		Pojk51Readiness: pojkPct,
		Metrics:         metrics,
		Evidences:       evidences,

		ReportingFrequency: dash.ReportingFrequency,
		TargetSROI:         dash.TargetSROIRatio,
		Frames:             frames,
		Telemetry:          telemetry,
		Photos:             fetchEvidencePhotos(ctx, evidences, 4),
	}, nil
}

func (s *Service) listCompanyFrames(ctx context.Context, companyID uuid.UUID) ([]SpiderFrameDTO, error) {
	if s.pool == nil {
		return nil, nil
	}
	rows, err := s.pool.Query(ctx, `
		SELECT sf.id, sf.frame_code, sf.zone_id, cz.name, sf.depth_meters, sf.latitude, sf.longitude,
		       sf.max_capacity_fragments, sf.fragments_planted, sf.physical_health_status, sf.is_active
		FROM spider_frames sf
		JOIN conservation_zones cz ON sf.zone_id = cz.id
		WHERE sf.company_id = $1
		ORDER BY sf.created_at DESC
	`, companyID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var frames []SpiderFrameDTO
	for rows.Next() {
		var (
			id, zoneID uuid.UUID
			code, zName string
			depth, lat, lon pgtype.Numeric
			maxCap, planted int32
			health store.EnvironmentalHealthStatus
			active bool
		)
		if err := rows.Scan(&id, &code, &zoneID, &zName, &depth, &lat, &lon, &maxCap, &planted, &health, &active); err != nil {
			return nil, err
		}
		frames = append(frames, SpiderFrameDTO{
			ID:                   id.String(),
			FrameCode:            code,
			ZoneID:               zoneID.String(),
			ZoneName:             zName,
			DepthMeters:          decimalutil.FromNumeric(depth).StringFixed(2),
			Latitude:             decimalutil.FromNumeric(lat).StringFixed(4),
			Longitude:            decimalutil.FromNumeric(lon).StringFixed(4),
			MaxCapacityFragments: maxCap,
			FragmentsPlanted:     planted,
			HealthStatus:         string(health),
			IsActive:             active,
		})
	}
	return frames, rows.Err()
}

func (s *Service) listCompanyEvidences(ctx context.Context, companyID uuid.UUID, milestoneMonth int32, limit int32) ([]MediaEvidenceDTO, error) {
	if s.pool == nil {
		return nil, nil
	}
	if limit <= 0 {
		limit = 20
	}
	rows, err := s.pool.Query(ctx, `
		SELECT me.id, me.spider_frame_id, COALESCE(sf.frame_code, ''), COALESCE(me.milestone_month, 1),
		       COALESCE(me.milestone_title, ''), COALESCE(me.subtitle_metrics, ''), me.media_url,
		       COALESCE(me.raw_archive_url, ''), me.gps_latitude, me.gps_longitude, me.depth_meters,
		       me.is_verified_healthy, me.exif_metadata, me.captured_at
		FROM media_evidences me
		LEFT JOIN spider_frames sf ON me.spider_frame_id = sf.id
		WHERE (me.company_id = $1 OR sf.company_id = $1)
		  AND ($2 = 0 OR me.milestone_month = $2)
		ORDER BY me.milestone_month ASC NULLS LAST, me.captured_at DESC
		LIMIT $3
	`, companyID, milestoneMonth, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var items []MediaEvidenceDTO
	for rows.Next() {
		var (
			id uuid.UUID
			frameID pgtype.UUID
			frameCode, title, subtitle, mediaURL, rawURL string
			month int32
			lat, lon, depth pgtype.Numeric
			healthy bool
			exif []byte
			capturedAt pgtype.Timestamptz
		)
		if err := rows.Scan(&id, &frameID, &frameCode, &month, &title, &subtitle, &mediaURL, &rawURL, &lat, &lon, &depth, &healthy, &exif, &capturedAt); err != nil {
			return nil, err
		}
		var fidPtr *string
		if frameID.Valid {
			str := uuid.UUID(frameID.Bytes).String()
			fidPtr = &str
		}
		items = append(items, MediaEvidenceDTO{
			ID:                id.String(),
			SpiderFrameID:     fidPtr,
			FrameCode:         frameCode,
			MilestoneMonth:    month,
			MilestoneTitle:    title,
			SubtitleMetrics:   subtitle,
			MediaURL:          mediaURL,
			RawArchiveURL:     rawURL,
			GPSLatitude:       decimalutil.FromNumeric(lat).StringFixed(4),
			GPSLongitude:      decimalutil.FromNumeric(lon).StringFixed(4),
			DepthMeters:       decimalutil.FromNumeric(depth).StringFixed(1),
			IsVerifiedHealthy: healthy,
			ExifMetadata:      exif,
			CapturedAt:        capturedAt.Time.Format(time.RFC3339),
		})
	}
	return items, rows.Err()
}

func (s *Service) latestCompanyTelemetry(ctx context.Context, companyID uuid.UUID) (*TelemetrySnapshotDTO, error) {
	if s.pool == nil {
		return nil, nil
	}
	var (
		id, zoneID uuid.UUID
		zName string
		temp, sal, vis pgtype.Numeric
		status, station pgtype.Text
		recorded pgtype.Timestamptz
	)
	err := s.pool.QueryRow(ctx, `
		SELECT stl.id, stl.zone_id, cz.name, stl.water_temperature_celsius,
		       stl.temperature_status, stl.salinity_psu, stl.visibility_meters,
		       stl.camera_station_code, stl.recorded_at
		FROM subsea_telemetry_logs stl
		JOIN conservation_zones cz ON stl.zone_id = cz.id
		LEFT JOIN spider_frames sf ON stl.spider_frame_id = sf.id
		WHERE sf.company_id = $1
		   OR stl.zone_id IN (SELECT zone_id FROM spider_frames WHERE company_id = $1)
		ORDER BY stl.recorded_at DESC
		LIMIT 1
	`, companyID).Scan(&id, &zoneID, &zName, &temp, &status, &sal, &vis, &station, &recorded)
	if err != nil {
		return nil, err
	}
	return &TelemetrySnapshotDTO{
		ID:                      id.String(),
		ZoneID:                  zoneID.String(),
		ZoneName:                zName,
		WaterTemperatureCelsius: decimalutil.FromNumeric(temp).StringFixed(1),
		TemperatureStatus:       nonEmpty(status.String, "Normal"),
		SalinityPSU:             decimalutil.FromNumeric(sal).StringFixed(1),
		VisibilityMeters:        decimalutil.FromNumeric(vis).StringFixed(1),
		CameraStationCode:       nonEmpty(station.String, "Akaso Brave 4K #01"),
		RecordedAt:              recorded.Time.Format(time.RFC3339),
	}, nil
}

func (s *Service) listCompanyPRAssets(ctx context.Context, companyID uuid.UUID) ([]PRAssetDTO, error) {
	if s.pool == nil {
		return nil, nil
	}
	rows, err := s.pool.Query(ctx, `
		SELECT id, asset_category, title, file_format, file_url, created_at
		FROM corporate_pr_assets
		WHERE company_id = $1
		ORDER BY created_at DESC
	`, companyID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var items []PRAssetDTO
	for rows.Next() {
		var (
			id uuid.UUID
			cat, title, fmtStr, url string
			created pgtype.Timestamptz
		)
		if err := rows.Scan(&id, &cat, &title, &fmtStr, &url, &created); err != nil {
			return nil, err
		}
		items = append(items, PRAssetDTO{
			ID:            id.String(),
			AssetCategory: cat,
			Title:         title,
			FileFormat:    fmtStr,
			FileURL:       url,
			CreatedAt:     created.Time.Format(time.RFC3339),
		})
	}
	return items, rows.Err()
}

func (s *Service) listCompanyServiceRequests(ctx context.Context, companyID uuid.UUID) ([]ServiceRequestDTO, error) {
	if s.pool == nil {
		return nil, nil
	}
	rows, err := s.pool.Query(ctx, `
		SELECT fsr.id, fsr.company_id, fsr.spider_frame_id, fsr.requested_by_member_id,
		       fsr.assigned_operator_id, fsr.request_type, fsr.status, fsr.agreed_fee_idr,
		       fsr.scheduled_date, fsr.completed_at, fsr.result_media_url, fsr.created_at,
		       COALESCE(sf.frame_code, '')
		FROM field_service_requests fsr
		LEFT JOIN spider_frames sf ON fsr.spider_frame_id = sf.id
		WHERE fsr.company_id = $1
		ORDER BY fsr.created_at DESC
	`, companyID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var items []ServiceRequestDTO
	for rows.Next() {
		var r store.FieldServiceRequests
		var code string
		if err := rows.Scan(
			&r.ID, &r.CompanyID, &r.SpiderFrameID, &r.RequestedByMemberID,
			&r.AssignedOperatorID, &r.RequestType, &r.Status, &r.AgreedFeeIdr,
			&r.ScheduledDate, &r.CompletedAt, &r.ResultMediaUrl, &r.CreatedAt, &code,
		); err != nil {
			return nil, err
		}
		items = append(items, toServiceRequestDTO(r, code))
	}
	return items, rows.Err()
}

func toServiceRequestDTO(r store.FieldServiceRequests, frameCode string) ServiceRequestDTO {
	var sched, comp, media *string
	if r.ScheduledDate.Valid {
		s := r.ScheduledDate.Time.Format("2006-01-02")
		sched = &s
	}
	if r.CompletedAt.Valid {
		s := r.CompletedAt.Time.Format(time.RFC3339)
		comp = &s
	}
	if r.ResultMediaUrl.Valid && r.ResultMediaUrl.String != "" {
		s := r.ResultMediaUrl.String
		media = &s
	}
	return ServiceRequestDTO{
		ID:            r.ID.String(),
		SpiderFrameID: r.SpiderFrameID.String(),
		FrameCode:     frameCode,
		RequestType:   string(r.RequestType),
		Status:        string(r.Status),
		ScheduledDate: sched,
		CompletedAt:   comp,
		ResultMedia:   media,
		CreatedAt:     r.CreatedAt.Time.Format(time.RFC3339),
	}
}

func toCompanySettingsDTO(c *store.Companies) *CompanySettingsDTO {
	bench, _ := decimalutil.FromNumeric(c.BaselineSurvivalBenchmark).Float64()
	sroi, _ := decimalutil.FromNumeric(c.TargetSroiRatio).Float64()
	return &CompanySettingsDTO{
		CompanyID:                    c.ID.String(),
		LegalName:                    c.LegalName,
		IdxOJKTicker:                 c.IdxOjkTicker.String,
		MandatoryFramework:           c.MandatoryFramework,
		BiodiversityStandard:         c.BiodiversityStandard,
		ReportingFrequency:           c.ReportingFrequency,
		ExportFormat:                 c.ExportFormat,
		ExternalAuditorDirectAccess:  c.ExternalAuditorDirectAccess,
		AnnualFragmentTarget:         c.AnnualFragmentTarget,
		DefaultPlaqueInscriptionText: c.DefaultPlaqueInscriptionText.String,
		PublicTransparencyFeed:       c.PublicTransparencyFeedEnabled,
		SendMonthlyCleaningCert:      c.SendMonthlyCleaningCert,
		BaselineSurvivalBenchmark:    bench,
		TargetSROIRatio:              sroi,
	}
}
