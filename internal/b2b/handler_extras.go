package b2b

import (
	"encoding/json"
	"errors"
	"github.com/Drewron0/bioverse-backend/internal/platform/httperr"
	"github.com/Drewron0/bioverse-backend/internal/platform/store"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/shopspring/decimal"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// Handlers for contracts, invoices, packages, PR assets, plaques, report
// auditor status and surveys, from the B2B backend branch.

func parseLimitOffset(r *http.Request) (int32, int32) {
	limit := int32(50)
	if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
		if v, err := strconv.Atoi(raw); err == nil && v > 0 && v <= 200 {
			limit = int32(v)
		}
	}
	offset := int32(0)
	if raw := strings.TrimSpace(r.URL.Query().Get("offset")); raw != "" {
		if v, err := strconv.Atoi(raw); err == nil && v >= 0 {
			offset = int32(v)
		}
	}
	return limit, offset
}

func (h *Handler) handleListClientServiceRequests(w http.ResponseWriter, r *http.Request) {
	member, ok := h.resolvePortalMember(w, r)
	if !ok {
		return
	}

	limit, offset := parseLimitOffset(r)
	items, err := h.service.ListServiceRequests(r.Context(), member.CompanyID, limit, offset)
	if err != nil {
		httperr.InternalServerError(w, r)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (h *Handler) handleListClientSurveys(w http.ResponseWriter, r *http.Request) {
	member, ok := h.resolvePortalMember(w, r)
	if !ok {
		return
	}

	limit, offset := parseLimitOffset(r)
	items, err := h.service.ListCompanySurveyRecords(r.Context(), member.CompanyID, limit, offset)
	if err != nil {
		httperr.InternalServerError(w, r)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

type createPackageRequest struct {
	SKUCode             string               `json:"sku_code"`
	Name                string               `json:"name"`
	PackageType         store.B2bPackageType `json:"package_type"`
	CurrencyCode        string               `json:"currency_code,omitempty"`
	PriceAmount         decimal.Decimal      `json:"price_amount"`
	SpiderFramesCount   int32                `json:"spider_frames_count"`
	CoralFragmentsCount int32                `json:"coral_fragments_count"`
	TreeSeedlingsCount  int32                `json:"tree_seedlings_count,omitempty"`
	IncludesPlaque      bool                 `json:"includes_plaque"`
	IncludesDashboard   bool                 `json:"includes_dashboard"`
}

func (h *Handler) handleAdminCreatePackage(w http.ResponseWriter, r *http.Request) {
	var req createPackageRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httperr.BadRequest(w, r, "Invalid request body", nil)
		return
	}
	if strings.TrimSpace(req.SKUCode) == "" || strings.TrimSpace(req.Name) == "" || req.PackageType == "" {
		httperr.BadRequest(w, r, "sku_code, name, and package_type are required", nil)
		return
	}

	pkg, err := h.service.CreateB2BPackage(r.Context(), CreateB2BPackageInput{
		SKUCode:             strings.TrimSpace(req.SKUCode),
		Name:                strings.TrimSpace(req.Name),
		PackageType:         req.PackageType,
		CurrencyCode:        strings.TrimSpace(req.CurrencyCode),
		PriceAmount:         req.PriceAmount,
		SpiderFramesCount:   req.SpiderFramesCount,
		CoralFragmentsCount: req.CoralFragmentsCount,
		TreeSeedlingsCount:  req.TreeSeedlingsCount,
		IncludesPlaque:      req.IncludesPlaque,
		IncludesDashboard:   req.IncludesDashboard,
	})
	if err != nil {
		httperr.InternalServerError(w, r)
		return
	}
	writeJSON(w, http.StatusCreated, pkg)
}

func (h *Handler) handleListPackages(w http.ResponseWriter, r *http.Request) {
	pkgs, err := h.service.ListActivePackages(r.Context())
	if err != nil {
		httperr.InternalServerError(w, r)
		return
	}
	if pkgs == nil {
		pkgs = []store.B2bPackages{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": pkgs})
}

func (h *Handler) handleListClientContracts(w http.ResponseWriter, r *http.Request) {
	member, ok := h.resolvePortalMember(w, r)
	if !ok {
		return
	}
	items, err := h.service.ListCompanyContracts(r.Context(), member.CompanyID)
	if err != nil {
		httperr.InternalServerError(w, r)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

type updateContractStatusRequest struct {
	Status store.ContractStatus `json:"status"`
}

func (h *Handler) handleAdminUpdateContractStatus(w http.ResponseWriter, r *http.Request) {
	contractID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httperr.BadRequest(w, r, "Invalid contract UUID", nil)
		return
	}
	var req updateContractStatusRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httperr.BadRequest(w, r, "Invalid request body", nil)
		return
	}
	switch req.Status {
	case store.ContractStatusDraft, store.ContractStatusPendingPayment, store.ContractStatusActive, store.ContractStatusExpired, store.ContractStatusTerminated:
	default:
		httperr.BadRequest(w, r, "Invalid contract status", nil)
		return
	}

	updated, err := h.service.UpdateContractStatus(r.Context(), contractID, req.Status)
	if err != nil {
		httperr.NotFound(w, r, "Contract not found")
		return
	}
	writeJSON(w, http.StatusOK, updated)
}

type createInvoiceRequest struct {
	ContractID              uuid.UUID               `json:"contract_id"`
	CreatedByMemberID       uuid.UUID               `json:"created_by_member_id"`
	SponsoredFramesCount    int32                   `json:"sponsored_frames_count"`
	SponsoredFragmentsCount int32                   `json:"sponsored_fragments_count"`
	CurrencyCode            string                  `json:"currency_code,omitempty"`
	TotalAmount             decimal.Decimal         `json:"total_amount"`
	SettlementCurrencyCode  string                  `json:"settlement_currency_code,omitempty"`
	SettlementAmount        decimal.Decimal         `json:"settlement_amount,omitempty"`
	FxRateSnapshot          decimal.Decimal         `json:"fx_rate_snapshot,omitempty"`
	PaymentMethod           store.PaymentMethodType `json:"payment_method"`
	PaymentProvider         string                  `json:"payment_provider,omitempty"`
	ExternalGatewayRef      string                  `json:"external_gateway_ref,omitempty"`
	InvoicePDFURL           string                  `json:"invoice_pdf_url,omitempty"`
	DueDate                 string                  `json:"due_date,omitempty"`
}

func (h *Handler) handleAdminCreateInvoice(w http.ResponseWriter, r *http.Request) {
	compID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httperr.BadRequest(w, r, "Invalid company UUID", nil)
		return
	}
	var req createInvoiceRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httperr.BadRequest(w, r, "Invalid request body", nil)
		return
	}
	if req.ContractID == uuid.Nil || req.CreatedByMemberID == uuid.Nil || req.PaymentMethod == "" {
		httperr.BadRequest(w, r, "contract_id, created_by_member_id, and payment_method are required", nil)
		return
	}
	dueDate := time.Now().UTC().AddDate(0, 0, 14)
	if s := strings.TrimSpace(req.DueDate); s != "" {
		if parsed, err := time.Parse("2006-01-02", s); err == nil {
			dueDate = parsed
		}
	}

	inv, err := h.service.CreateSponsorshipInvoice(r.Context(), CreateSponsorshipInvoiceInput{
		CompanyID:               compID,
		ContractID:              req.ContractID,
		CreatedByMemberID:       req.CreatedByMemberID,
		SponsoredFramesCount:    req.SponsoredFramesCount,
		SponsoredFragmentsCount: req.SponsoredFragmentsCount,
		CurrencyCode:            strings.TrimSpace(req.CurrencyCode),
		TotalAmount:             req.TotalAmount,
		SettlementCurrencyCode:  strings.TrimSpace(req.SettlementCurrencyCode),
		SettlementAmount:        req.SettlementAmount,
		FxRateSnapshot:          req.FxRateSnapshot,
		PaymentMethod:           req.PaymentMethod,
		PaymentProvider:         strings.TrimSpace(req.PaymentProvider),
		ExternalGatewayRef:      strings.TrimSpace(req.ExternalGatewayRef),
		InvoicePDFURL:           strings.TrimSpace(req.InvoicePDFURL),
		DueDate:                 dueDate,
	})
	if err != nil {
		httperr.InternalServerError(w, r)
		return
	}
	writeJSON(w, http.StatusCreated, inv)
}

func (h *Handler) handleAdminListInvoices(w http.ResponseWriter, r *http.Request) {
	compID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httperr.BadRequest(w, r, "Invalid company UUID", nil)
		return
	}
	items, err := h.service.ListCompanyInvoices(r.Context(), compID)
	if err != nil {
		httperr.InternalServerError(w, r)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (h *Handler) handleListClientInvoices(w http.ResponseWriter, r *http.Request) {
	member, ok := h.resolvePortalMember(w, r)
	if !ok {
		return
	}
	items, err := h.service.ListCompanyInvoices(r.Context(), member.CompanyID)
	if err != nil {
		httperr.InternalServerError(w, r)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

type markInvoicePaidRequest struct {
	PaymentProofURL    string      `json:"payment_proof_url,omitempty"`
	ExternalGatewayRef string      `json:"external_gateway_ref,omitempty"`
	FrameIDs           []uuid.UUID `json:"frame_ids,omitempty"`
}

func (h *Handler) handleAdminMarkInvoicePaid(w http.ResponseWriter, r *http.Request) {
	invID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httperr.BadRequest(w, r, "Invalid invoice UUID", nil)
		return
	}
	var req markInvoicePaidRequest
	_ = json.NewDecoder(r.Body).Decode(&req)

	inv, err := h.service.MarkInvoicePaid(r.Context(), invID, req.PaymentProofURL, req.ExternalGatewayRef, req.FrameIDs)
	if err != nil {
		httperr.NotFound(w, r, "Invoice not found")
		return
	}
	writeJSON(w, http.StatusOK, inv)
}

type createPRAssetRequest struct {
	SpiderFrameID *uuid.UUID `json:"spider_frame_id,omitempty"`
	AssetCategory string     `json:"asset_category"`
	Title         string     `json:"title"`
	FileFormat    string     `json:"file_format"`
	FileURL       string     `json:"file_url"`
}

func (h *Handler) handleAdminCreatePRAsset(w http.ResponseWriter, r *http.Request) {
	compID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httperr.BadRequest(w, r, "Invalid company UUID", nil)
		return
	}
	var req createPRAssetRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httperr.BadRequest(w, r, "Invalid request body", nil)
		return
	}
	if strings.TrimSpace(req.AssetCategory) == "" || strings.TrimSpace(req.Title) == "" || strings.TrimSpace(req.FileFormat) == "" || strings.TrimSpace(req.FileURL) == "" {
		httperr.BadRequest(w, r, "asset_category, title, file_format, and file_url are required", nil)
		return
	}

	asset, err := h.service.CreateCorporatePRAsset(r.Context(), CreateCorporatePRAssetInput{
		CompanyID:     compID,
		SpiderFrameID: req.SpiderFrameID,
		AssetCategory: strings.TrimSpace(req.AssetCategory),
		Title:         strings.TrimSpace(req.Title),
		FileFormat:    strings.TrimSpace(req.FileFormat),
		FileURL:       strings.TrimSpace(req.FileURL),
	})
	if err != nil {
		httperr.InternalServerError(w, r)
		return
	}
	writeJSON(w, http.StatusCreated, asset)
}

type updateFramePlaqueRequest struct {
	PlaqueInscriptionText *string `json:"plaque_inscription_text,omitempty"`
	PlaqueMaterial        *string `json:"plaque_material,omitempty"`
	PlaqueDimensions      *string `json:"plaque_dimensions,omitempty"`
	Plaque3DPreviewURL    *string `json:"plaque_3d_preview_url,omitempty"`
}

func (h *Handler) handleUpdateClientFramePlaque(w http.ResponseWriter, r *http.Request) {
	member, ok := h.resolvePortalMember(w, r)
	if !ok {
		return
	}
	if !CanGenerateESGReport(member) {
		httperr.Forbidden(w, r, "Insufficient B2B role or permission to customize subsea plaques")
		return
	}
	frameID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httperr.BadRequest(w, r, "Invalid frame UUID", nil)
		return
	}
	var req updateFramePlaqueRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httperr.BadRequest(w, r, "Invalid request body", nil)
		return
	}

	frame, err := h.service.UpdateFramePlaque(r.Context(), member.CompanyID, frameID, UpdateFramePlaqueInput{
		PlaqueInscriptionText: req.PlaqueInscriptionText,
		PlaqueMaterial:        req.PlaqueMaterial,
		PlaqueDimensions:      req.PlaqueDimensions,
		Plaque3DPreviewURL:    req.Plaque3DPreviewURL,
	})
	if err != nil {
		if errors.Is(err, ErrFrameNotOwnedByCompany) {
			httperr.Forbidden(w, r, "Spider frame does not belong to your company")
			return
		}
		httperr.InternalServerError(w, r)
		return
	}
	writeJSON(w, http.StatusOK, frame)
}

type updateReportAuditStatusRequest struct {
	AuditorStatus     store.ReportAuditStatus `json:"auditor_status"`
	VisualAnnexZipURL string                  `json:"visual_annex_zip_url,omitempty"`
}

func isValidReportAuditStatus(s store.ReportAuditStatus) bool {
	switch s {
	case store.ReportAuditStatusDraft, store.ReportAuditStatusSubmitted, store.ReportAuditStatusUnderReview, store.ReportAuditStatusCertified, store.ReportAuditStatusRejected:
		return true
	default:
		return false
	}
}

func (h *Handler) handleAdminUpdateReportStatus(w http.ResponseWriter, r *http.Request) {
	reportID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httperr.BadRequest(w, r, "Invalid report UUID", nil)
		return
	}
	var req updateReportAuditStatusRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httperr.BadRequest(w, r, "Invalid request body", nil)
		return
	}
	if !isValidReportAuditStatus(req.AuditorStatus) {
		httperr.BadRequest(w, r, "Invalid auditor_status", nil)
		return
	}

	updated, err := h.service.UpdateESGAuditReportStatus(r.Context(), reportID, req.AuditorStatus, req.VisualAnnexZipURL)
	if err != nil {
		if errors.Is(err, ErrReportNotFound) {
			httperr.NotFound(w, r, "ESG audit report not found")
			return
		}
		httperr.InternalServerError(w, r)
		return
	}
	writeJSON(w, http.StatusOK, toEsgReportDTO(*updated))
}

func (h *Handler) handleClientUpdateReportStatus(w http.ResponseWriter, r *http.Request) {
	member, ok := h.resolvePortalMember(w, r)
	if !ok {
		return
	}
	if !CanSignOffESGReport(member) {
		httperr.Forbidden(w, r, "Insufficient B2B role or sign_off permission to update ESG report status")
		return
	}
	reportID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httperr.BadRequest(w, r, "Invalid report UUID", nil)
		return
	}
	// Enforce multi-tenant ownership check before updating
	if _, err := h.service.BuildReportExportPayload(r.Context(), member.CompanyID, reportID); err != nil {
		if errors.Is(err, ErrReportNotFound) {
			httperr.NotFound(w, r, "ESG audit report not found")
			return
		}
		httperr.InternalServerError(w, r)
		return
	}

	var req updateReportAuditStatusRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httperr.BadRequest(w, r, "Invalid request body", nil)
		return
	}
	if !isValidReportAuditStatus(req.AuditorStatus) {
		httperr.BadRequest(w, r, "Invalid auditor_status", nil)
		return
	}

	updated, err := h.service.UpdateESGAuditReportStatus(r.Context(), reportID, req.AuditorStatus, req.VisualAnnexZipURL)
	if err != nil {
		httperr.InternalServerError(w, r)
		return
	}
	writeJSON(w, http.StatusOK, toEsgReportDTO(*updated))
}
