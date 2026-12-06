package b2b

import (
	"context"
	"errors"
	"fmt"
	"github.com/Drewron0/bioverse-backend/internal/platform/database"
	"github.com/Drewron0/bioverse-backend/internal/platform/decimalutil"
	"github.com/Drewron0/bioverse-backend/internal/platform/store"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/shopspring/decimal"
	"strings"
	"time"
)

// ErrFrameNotOwnedByCompany means the spider frame belongs to another company.
var ErrFrameNotOwnedByCompany = errors.New("spider frame does not belong to this company")

// Contract, invoice, package, PR asset, plaque and survey operations
// from the B2B backend branch.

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
