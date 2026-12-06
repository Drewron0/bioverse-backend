package b2b

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/Drewron0/bioverse-backend/internal/identity"
	"github.com/Drewron0/bioverse-backend/internal/platform/decimalutil"
	"github.com/Drewron0/bioverse-backend/internal/platform/httperr"
	"github.com/Drewron0/bioverse-backend/internal/platform/store"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/shopspring/decimal"
)

// Handler serves HTTP endpoints for the B2B portal.
type Handler struct {
	service *Service
}

// NewHandler constructs a B2B HTTP handler.
func NewHandler(svc *Service) *Handler {
	return &Handler{service: svc}
}

// RegisterRoutes registers B2B admin and client portal endpoints.
func (h *Handler) RegisterRoutes(r chi.Router, adminMiddleware, userMiddleware func(http.Handler) http.Handler) {
	r.Group(func(protected chi.Router) {
		protected.Use(adminMiddleware)
		protected.Use(identity.RequireAdminRole("super_admin", "operations", "finance"))

		// Admin B2B & ESG endpoints
		protected.Post("/v1/admin/b2b/companies", h.handleRegisterCompany)
		protected.Get("/v1/admin/b2b/companies/{id}", h.handleGetCompany)
		protected.Post("/v1/admin/b2b/companies/{id}/members", h.handleAddMember)
		protected.Get("/v1/admin/b2b/companies/{id}/members", h.handleListMembers)
		protected.Post("/v1/admin/b2b/companies/{id}/contracts", h.handleCreateContract)
		protected.Patch("/v1/admin/b2b/contracts/{id}/status", h.handleAdminUpdateContractStatus)
		protected.Post("/v1/admin/b2b/companies/{id}/invoices", h.handleAdminCreateInvoice)
		protected.Get("/v1/admin/b2b/companies/{id}/invoices", h.handleAdminListInvoices)
		protected.Post("/v1/admin/b2b/invoices/{id}/mark-paid", h.handleAdminMarkInvoicePaid)
		protected.Post("/v1/admin/b2b/packages", h.handleAdminCreatePackage)
		protected.Get("/v1/admin/b2b/packages", h.handleListPackages)
		protected.Post("/v1/admin/b2b/companies/{id}/esg/metrics", h.handleRecordESGMetric)
		protected.Post("/v1/admin/b2b/companies/{id}/esg/reports", h.handleGenerateESGReport)
		protected.Get("/v1/admin/b2b/companies/{id}/esg/reports", h.handleListESGReports)
		protected.Patch("/v1/admin/b2b/reports/{id}/auditor-status", h.handleAdminUpdateReportStatus)
		protected.Post("/v1/admin/b2b/companies/{id}/pr-assets", h.handleAdminCreatePRAsset)
		protected.Post("/v1/admin/b2b/service-requests/{id}/complete", h.handleCompleteServiceRequest)
	})

	r.Group(func(portal chi.Router) {
		portal.Use(userMiddleware)

		// B2B Client Web Portal (accessible to authenticated corporate members with RBAC checks)
		portal.Get("/v1/b2b/dashboard", h.handleGetClientDashboard)
		portal.Get("/v1/b2b/packages", h.handleListPackages)
		portal.Get("/v1/b2b/contracts", h.handleListClientContracts)
		portal.Get("/v1/b2b/invoices", h.handleListClientInvoices)
		portal.Get("/v1/b2b/surveys", h.handleListClientSurveys)
		portal.Patch("/v1/b2b/reports/{id}/auditor-status", h.handleClientUpdateReportStatus)
		portal.Patch("/v1/b2b/frames/{id}/plaque", h.handleUpdateClientFramePlaque)
		portal.Get("/v1/b2b/service-requests", h.handleListClientServiceRequests)
		portal.Get("/v1/b2b/visual-proof", h.handleGetClientVisualProof)
		portal.Get("/v1/b2b/media-archive.zip", h.handleDownloadMediaArchive)
		portal.Get("/v1/b2b/metrics", h.handleListClientMetrics)
		portal.Get("/v1/b2b/metrics/export", h.handleExportClientMetricsCSV)
		portal.Get("/v1/b2b/reports", h.handleListClientReports)
		portal.Post("/v1/b2b/reports/generate", h.handleGenerateClientReport)
		portal.Get("/v1/b2b/reports/{id}/download", h.handleDownloadClientReport)
		portal.Get("/v1/b2b/brand-assets", h.handleGetClientBrandAssets)
		portal.Get("/v1/b2b/pr-kit", h.handleDownloadPRKit)
		portal.Post("/v1/b2b/service-requests", h.handleCreateClientServiceRequest)
		portal.Get("/v1/b2b/settings", h.handleGetClientSettings)
		portal.Patch("/v1/b2b/settings", h.handleUpdateClientSettings)
		portal.Get("/v1/b2b/members", h.handleListClientMembers)
		portal.Post("/v1/b2b/members", h.handleAddClientMember)
	})
}

type registerCompanyRequest struct {
	LegalName             string `json:"legal_name"`
	OJKTicker             string `json:"ojk_ticker,omitempty"`
	VectorLogoURL         string `json:"vector_logo_url,omitempty"`
	PICName               string `json:"pic_name"`
	WorkEmail             string `json:"work_email"`
	ContactPhone          string `json:"contact_phone"`
	AnnualFragmentTarget  int32  `json:"annual_fragment_target"`
	PlaqueInscriptionText string `json:"plaque_inscription_text,omitempty"`
}

func (h *Handler) handleRegisterCompany(w http.ResponseWriter, r *http.Request) {
	var req registerCompanyRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httperr.BadRequest(w, r, "Invalid request body", nil)
		return
	}
	if req.LegalName == "" || req.PICName == "" || req.WorkEmail == "" {
		httperr.BadRequest(w, r, "legal_name, pic_name, and work_email are required", nil)
		return
	}

	comp, err := h.service.RegisterCompany(r.Context(), RegisterCompanyInput{
		LegalName:             req.LegalName,
		OJKTicker:             req.OJKTicker,
		VectorLogoURL:         req.VectorLogoURL,
		PICName:               req.PICName,
		WorkEmail:             req.WorkEmail,
		ContactPhone:          req.ContactPhone,
		AnnualFragmentTarget:  req.AnnualFragmentTarget,
		PlaqueInscriptionText: req.PlaqueInscriptionText,
	})
	if err != nil {
		httperr.InternalServerError(w, r)
		return
	}

	writeJSON(w, http.StatusCreated, comp)
}

func (h *Handler) handleGetCompany(w http.ResponseWriter, r *http.Request) {
	idStr := chi.URLParam(r, "id")
	compID, err := uuid.Parse(idStr)
	if err != nil {
		httperr.BadRequest(w, r, "Invalid company UUID", nil)
		return
	}

	comp, err := h.service.GetCompany(r.Context(), compID)
	if err != nil {
		if errors.Is(err, ErrCompanyNotFound) {
			httperr.NotFound(w, r, "Company not found")
			return
		}
		httperr.InternalServerError(w, r)
		return
	}

	writeJSON(w, http.StatusOK, comp)
}

type addMemberRequest struct {
	FullName string             `json:"full_name"`
	Email    string             `json:"email"`
	Role     store.B2bRole      `json:"role"`
	Perm     store.B2bPermission `json:"permission"`
}

func (h *Handler) handleAddMember(w http.ResponseWriter, r *http.Request) {
	idStr := chi.URLParam(r, "id")
	compID, err := uuid.Parse(idStr)
	if err != nil {
		httperr.BadRequest(w, r, "Invalid company UUID", nil)
		return
	}

	var req addMemberRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httperr.BadRequest(w, r, "Invalid request body", nil)
		return
	}

	member, err := h.service.AddCompanyMember(r.Context(), compID, req.FullName, req.Email, req.Role, req.Perm)
	if err != nil {
		httperr.InternalServerError(w, r)
		return
	}

	writeJSON(w, http.StatusCreated, member)
}

func (h *Handler) handleListMembers(w http.ResponseWriter, r *http.Request) {
	idStr := chi.URLParam(r, "id")
	compID, err := uuid.Parse(idStr)
	if err != nil {
		httperr.BadRequest(w, r, "Invalid company UUID", nil)
		return
	}

	members, err := h.service.ListCompanyMembers(r.Context(), compID)
	if err != nil {
		httperr.InternalServerError(w, r)
		return
	}

	if members == nil {
		members = []store.CompanyMembers{}
	}
	writeJSON(w, http.StatusOK, members)
}

type createContractRequest struct {
	PackageID       uuid.UUID       `json:"package_id"`
	CreatedByMember uuid.UUID       `json:"created_by_member_id"`
	ContractValue   decimal.Decimal `json:"contract_value"`
	CurrencyCode    string          `json:"currency_code,omitempty"`
	StartDate       string          `json:"start_date,omitempty"`
	EndDate         string          `json:"end_date,omitempty"`
	ProjectID       uuid.UUID       `json:"project_id"`
	EmployeeQuota   int32           `json:"employee_quota"`
}

func (h *Handler) handleCreateContract(w http.ResponseWriter, r *http.Request) {
	idStr := chi.URLParam(r, "id")
	compID, err := uuid.Parse(idStr)
	if err != nil {
		httperr.BadRequest(w, r, "Invalid company UUID", nil)
		return
	}

	var req createContractRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httperr.BadRequest(w, r, "Invalid request body", nil)
		return
	}

	start := time.Now().UTC()
	if s, err := time.Parse("2006-01-02", strings.TrimSpace(req.StartDate)); err == nil {
		start = s
	}
	end := start.AddDate(1, 0, 0)
	if e, err := time.Parse("2006-01-02", strings.TrimSpace(req.EndDate)); err == nil {
		end = e
	}
	currency := "USD"
	if strings.TrimSpace(req.CurrencyCode) != "" {
		currency = strings.TrimSpace(req.CurrencyCode)
	}

	contract, quota, err := h.service.CreateContract(r.Context(), CreateContractInput{
		CompanyID:       compID,
		PackageID:       req.PackageID,
		CreatedByMember: req.CreatedByMember,
		ContractValue:   req.ContractValue,
		CurrencyCode:    currency,
		StartDate:       start,
		EndDate:         end,
	}, req.ProjectID, req.EmployeeQuota)
	if err != nil {
		httperr.InternalServerError(w, r)
		return
	}

	writeJSON(w, http.StatusCreated, map[string]any{
		"contract_id":    contract.ID,
		"status":         contract.Status,
		"contract_value": decimalutil.FromNumeric(contract.ContractValue).StringFixed(2),
		"created_at":     contract.CreatedAt.Time.Format(time.RFC3339),
		"quota":          quota,
	})
}

func (h *Handler) handleClaimQuota(w http.ResponseWriter, r *http.Request) {
	idStr := chi.URLParam(r, "id")
	quotaID, err := uuid.Parse(idStr)
	if err != nil {
		httperr.BadRequest(w, r, "Invalid quota UUID", nil)
		return
	}

	quota, err := h.service.ClaimSponsoredQuota(r.Context(), quotaID)
	if err != nil {
		if errors.Is(err, ErrQuotaExhausted) {
			httperr.Forbidden(w, r, "Sponsored adoption quota exhausted")
			return
		}
		httperr.InternalServerError(w, r)
		return
	}

	writeJSON(w, http.StatusOK, quota)
}

type recordESGMetricRequest struct {
	FiscalYear int32           `json:"fiscal_year"`
	Quarter    int32           `json:"fiscal_quarter"`
	Indicator  string          `json:"indicator_name"`
	Unit       string          `json:"unit"`
	Baseline   decimal.Decimal `json:"baseline_value"`
	Current    decimal.Decimal `json:"current_value"`
	Target     decimal.Decimal `json:"target_value"`
}

func (h *Handler) handleRecordESGMetric(w http.ResponseWriter, r *http.Request) {
	idStr := chi.URLParam(r, "id")
	compID, err := uuid.Parse(idStr)
	if err != nil {
		httperr.BadRequest(w, r, "Invalid company UUID", nil)
		return
	}

	var req recordESGMetricRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httperr.BadRequest(w, r, "Invalid request body", nil)
		return
	}

	metric, err := h.service.RecordESGBiodiversityMetric(r.Context(), compID, req.FiscalYear, req.Quarter, req.Indicator, req.Unit, req.Baseline, req.Current, req.Target)
	if err != nil {
		httperr.InternalServerError(w, r)
		return
	}

	writeJSON(w, http.StatusCreated, metric)
}

type generateESGReportRequest struct {
	MemberID *uuid.UUID `json:"member_id,omitempty"`
	Title    string     `json:"title"`
	Year     int32      `json:"fiscal_year"`
	Quarter  int32      `json:"fiscal_quarter"`
	PDFURL   string     `json:"pdf_url"`
	CSVURL   string     `json:"csv_url"`
}

func (h *Handler) handleGenerateESGReport(w http.ResponseWriter, r *http.Request) {
	idStr := chi.URLParam(r, "id")
	compID, err := uuid.Parse(idStr)
	if err != nil {
		httperr.BadRequest(w, r, "Invalid company UUID", nil)
		return
	}

	var req generateESGReportRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httperr.BadRequest(w, r, "Invalid request body", nil)
		return
	}

	rep, err := h.service.GenerateESGAuditReport(r.Context(), compID, req.MemberID, req.Title, req.Year, req.Quarter, req.PDFURL, req.CSVURL)
	if err != nil {
		httperr.InternalServerError(w, r)
		return
	}

	receipt := map[string]any{
		"report_id":      rep.ID,
		"auditor_status": rep.AuditorStatus,
		"message":        "ESG audit report compilation in progress.",
		"created_at":     rep.CreatedAt,
	}
	writeJSON(w, http.StatusAccepted, receipt)
}

type EsgReportDTO struct {
	ID                   uuid.UUID `json:"id"`
	CompanyID            uuid.UUID `json:"company_id"`
	Title                string    `json:"title"`
	FiscalYear           int32     `json:"fiscal_year"`
	FiscalQuarter        int32     `json:"fiscal_quarter"`
	ReportingPeriodLabel string    `json:"reporting_period_label"`
	Pojk51ReadinessPct   string    `json:"pojk51_readiness_pct"`
	AssuranceGrade       string    `json:"assurance_grade"`
	AuditorStatus        string    `json:"auditor_status"`
	ChapterPdfURL        *string   `json:"chapter_pdf_url"`
	RawDatasetCsvURL     *string   `json:"raw_dataset_csv_url"`
	CreatedAt            string    `json:"created_at"`
}

func toEsgReportDTO(rep store.EsgAuditReports) EsgReportDTO {
	var pdf *string
	if rep.ChapterPdfUrl.Valid && rep.ChapterPdfUrl.String != "" {
		pdf = &rep.ChapterPdfUrl.String
	}
	var csv *string
	if rep.RawDatasetCsvUrl.Valid && rep.RawDatasetCsvUrl.String != "" {
		csv = &rep.RawDatasetCsvUrl.String
	}

	return EsgReportDTO{
		ID:                   rep.ID,
		CompanyID:            rep.CompanyID,
		Title:                rep.Title,
		FiscalYear:           rep.FiscalYear,
		FiscalQuarter:        rep.FiscalQuarter,
		ReportingPeriodLabel: rep.ReportingPeriodLabel,
		Pojk51ReadinessPct:   decimalutil.FromNumeric(rep.Pojk51ReadinessPct).StringFixed(2),
		AssuranceGrade:       rep.AssuranceGrade,
		AuditorStatus:        string(rep.AuditorStatus),
		ChapterPdfURL:        pdf,
		RawDatasetCsvURL:     csv,
		CreatedAt:            rep.CreatedAt.Time.Format(time.RFC3339),
	}
}

func (h *Handler) handleListESGReports(w http.ResponseWriter, r *http.Request) {
	idStr := chi.URLParam(r, "id")
	compID, err := uuid.Parse(idStr)
	if err != nil {
		httperr.BadRequest(w, r, "Invalid company UUID", nil)
		return
	}

	reports, err := h.service.ListESGAuditReports(r.Context(), compID)
	if err != nil {
		httperr.InternalServerError(w, r)
		return
	}

	items := make([]EsgReportDTO, len(reports))
	for i, rep := range reports {
		items[i] = toEsgReportDTO(rep)
	}

	writeJSON(w, http.StatusOK, items)
}

func (h *Handler) handleGetClientDashboard(w http.ResponseWriter, r *http.Request) {
	userID, ok := identity.GetUserIDFromContext(r.Context())
	if !ok {
		httperr.Unauthorized(w, r, "Authentication required")
		return
	}

	member, err := h.service.GetMemberByUserID(r.Context(), userID)
	if err != nil {
		httperr.Forbidden(w, r, "User is not an active member of any registered corporate company")
		return
	}

	dash, err := h.service.GetCorporateDashboard(r.Context(), member.CompanyID)
	if err != nil {
		httperr.InternalServerError(w, r)
		return
	}

	writeJSON(w, http.StatusOK, dash)
}

func (h *Handler) handleListClientReports(w http.ResponseWriter, r *http.Request) {
	userID, ok := identity.GetUserIDFromContext(r.Context())
	if !ok {
		httperr.Unauthorized(w, r, "Authentication required")
		return
	}

	member, err := h.service.GetMemberByUserID(r.Context(), userID)
	if err != nil {
		httperr.Forbidden(w, r, "User is not an active member of any registered corporate company")
		return
	}

	reports, err := h.service.ListESGAuditReports(r.Context(), member.CompanyID)
	if err != nil {
		httperr.InternalServerError(w, r)
		return
	}

	items := make([]EsgReportDTO, len(reports))
	for i, rep := range reports {
		items[i] = toEsgReportDTO(rep)
	}

	writeJSON(w, http.StatusOK, items)
}

func (h *Handler) resolvePortalMember(w http.ResponseWriter, r *http.Request) (*store.CompanyMembers, bool) {
	userID, ok := identity.GetUserIDFromContext(r.Context())
	if !ok {
		httperr.Unauthorized(w, r, "Authentication required")
		return nil, false
	}
	member, err := h.service.GetMemberByUserID(r.Context(), userID)
	if err != nil {
		httperr.Forbidden(w, r, "User is not an active member of any registered corporate company")
		return nil, false
	}
	return member, true
}

func (h *Handler) handleGetClientVisualProof(w http.ResponseWriter, r *http.Request) {
	member, ok := h.resolvePortalMember(w, r)
	if !ok {
		return
	}
	var month int32
	if mStr := strings.TrimSpace(r.URL.Query().Get("month")); mStr != "" {
		if parsed, err := strconv.Atoi(mStr); err == nil && (parsed == 1 || parsed == 3 || parsed == 6) {
			month = int32(parsed)
		}
	}
	vp, err := h.service.GetVisualProof(r.Context(), member.CompanyID, month)
	if err != nil {
		httperr.InternalServerError(w, r)
		return
	}
	writeJSON(w, http.StatusOK, vp)
}

func (h *Handler) handleDownloadMediaArchive(w http.ResponseWriter, r *http.Request) {
	member, ok := h.resolvePortalMember(w, r)
	if !ok {
		return
	}
	comp, err := h.service.GetCompany(r.Context(), member.CompanyID)
	if err != nil {
		httperr.InternalServerError(w, r)
		return
	}
	vp, err := h.service.GetVisualProof(r.Context(), member.CompanyID, 0)
	if err != nil {
		httperr.InternalServerError(w, r)
		return
	}
	zipBytes, err := BuildMediaArchiveZIP(comp.LegalName, vp.Frames, vp.OceanographicTelemetry, vp.PhotographicEvidence)
	if err != nil {
		httperr.InternalServerError(w, r)
		return
	}
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", `attachment; filename="bioverse-4k-media-archive.zip"`)
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(zipBytes)
}

func (h *Handler) handleListClientMetrics(w http.ResponseWriter, r *http.Request) {
	member, ok := h.resolvePortalMember(w, r)
	if !ok {
		return
	}
	var year int32
	if yStr := r.URL.Query().Get("year"); yStr != "" {
		if y, err := strconv.Atoi(yStr); err == nil && y > 0 {
			year = int32(y)
		}
	}
	metrics, err := h.service.ListCompanyMetrics(r.Context(), member.CompanyID, year)
	if err != nil {
		httperr.InternalServerError(w, r)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": metrics})
}

func (h *Handler) handleExportClientMetricsCSV(w http.ResponseWriter, r *http.Request) {
	member, ok := h.resolvePortalMember(w, r)
	if !ok {
		return
	}
	comp, err := h.service.GetCompany(r.Context(), member.CompanyID)
	if err != nil {
		httperr.InternalServerError(w, r)
		return
	}
	metrics, err := h.service.ListCompanyMetrics(r.Context(), member.CompanyID, 0)
	if err != nil {
		httperr.InternalServerError(w, r)
		return
	}
	csvBytes := BuildMetricsCSV(comp.LegalName, metrics)
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="bioverse-biodiversity-metrics.csv"`)
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(csvBytes)
}

type generateClientReportRequest struct {
	Title         string `json:"title"`
	FiscalYear    int32  `json:"fiscal_year"`
	FiscalQuarter int32  `json:"fiscal_quarter"`
}

func (h *Handler) handleGenerateClientReport(w http.ResponseWriter, r *http.Request) {
	member, ok := h.resolvePortalMember(w, r)
	if !ok {
		return
	}
	if !CanWrite(member.Permission) {
		httperr.Forbidden(w, r, "External auditors and view-only members cannot generate new reports")
		return
	}
	var req generateClientReportRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httperr.BadRequest(w, r, "Invalid request body", nil)
		return
	}
	if req.FiscalYear == 0 {
		req.FiscalYear = int32(time.Now().UTC().Year())
	}
	if req.FiscalQuarter < 1 || req.FiscalQuarter > 4 {
		req.FiscalQuarter = int32((int(time.Now().UTC().Month())-1)/3 + 1)
	}
	if strings.TrimSpace(req.Title) == "" {
		req.Title = fmt.Sprintf("Q%d %d ESG Biodiversity Compliance Audit", req.FiscalQuarter, req.FiscalYear)
	}

	rep, err := h.service.GenerateESGAuditReport(r.Context(), member.CompanyID, &member.ID, req.Title, req.FiscalYear, req.FiscalQuarter, "", "")
	if err != nil {
		httperr.InternalServerError(w, r)
		return
	}
	writeJSON(w, http.StatusCreated, toEsgReportDTO(*rep))
}

func (h *Handler) handleDownloadClientReport(w http.ResponseWriter, r *http.Request) {
	member, ok := h.resolvePortalMember(w, r)
	if !ok {
		return
	}
	repID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httperr.BadRequest(w, r, "Invalid report UUID", nil)
		return
	}
	payload, err := h.service.BuildReportExportPayload(r.Context(), member.CompanyID, repID)
	if err != nil {
		if errors.Is(err, ErrReportNotFound) {
			httperr.NotFound(w, r, "ESG report not found")
			return
		}
		httperr.InternalServerError(w, r)
		return
	}

	format := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("format")))
	if format == "" {
		format = "pdf"
	}
	switch format {
	case "csv":
		w.Header().Set("Content-Type", "text/csv; charset=utf-8")
		w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="esg-report-%s.csv"`, repID.String()[:8]))
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(BuildESGCSV(payload))
	case "zip":
		zipBytes, err := BuildESGZIP(payload)
		if err != nil {
			httperr.InternalServerError(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/zip")
		w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="esg-audit-bundle-%s.zip"`, repID.String()[:8]))
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(zipBytes)
	default:
		w.Header().Set("Content-Type", "application/pdf")
		w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="esg-audit-report-%s.pdf"`, repID.String()[:8]))
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(BuildESGPDF(payload))
	}
}

func (h *Handler) handleGetClientBrandAssets(w http.ResponseWriter, r *http.Request) {
	member, ok := h.resolvePortalMember(w, r)
	if !ok {
		return
	}
	res, err := h.service.GetBrandAssets(r.Context(), member.CompanyID)
	if err != nil {
		httperr.InternalServerError(w, r)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (h *Handler) handleDownloadPRKit(w http.ResponseWriter, r *http.Request) {
	member, ok := h.resolvePortalMember(w, r)
	if !ok {
		return
	}
	comp, err := h.service.GetCompany(r.Context(), member.CompanyID)
	if err != nil {
		httperr.InternalServerError(w, r)
		return
	}
	assets, err := h.service.GetBrandAssets(r.Context(), member.CompanyID)
	if err != nil {
		httperr.InternalServerError(w, r)
		return
	}
	zipBytes, err := BuildPRKitZIP(comp.LegalName, comp.IdxOjkTicker.String, assets.PlaqueInscriptionText, assets.Frames, assets.PRAssets)
	if err != nil {
		httperr.InternalServerError(w, r)
		return
	}
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", `attachment; filename="bioverse-pr-media-kit.zip"`)
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(zipBytes)
}

type createServiceRequestBody struct {
	SpiderFrameID uuid.UUID         `json:"spider_frame_id"`
	RequestType   store.RequestType `json:"request_type"`
	ScheduledDate string            `json:"scheduled_date,omitempty"`
}

func (h *Handler) handleCreateClientServiceRequest(w http.ResponseWriter, r *http.Request) {
	member, ok := h.resolvePortalMember(w, r)
	if !ok {
		return
	}
	if !CanWrite(member.Permission) {
		httperr.Forbidden(w, r, "Insufficient role permission to request field services")
		return
	}
	var req createServiceRequestBody
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httperr.BadRequest(w, r, "Invalid request body", nil)
		return
	}
	if req.SpiderFrameID == uuid.Nil {
		httperr.BadRequest(w, r, "spider_frame_id is required", nil)
		return
	}
	if req.RequestType == "" {
		req.RequestType = store.RequestTypePhotoDocumentation
	}
	var schedPtr *time.Time
	if strings.TrimSpace(req.ScheduledDate) != "" {
		if t, err := time.Parse("2006-01-02", strings.TrimSpace(req.ScheduledDate)); err == nil {
			schedPtr = &t
		}
	}
	created, err := h.service.CreateServiceRequest(r.Context(), member.CompanyID, member.ID, req.SpiderFrameID, req.RequestType, schedPtr)
	if err != nil {
		httperr.InternalServerError(w, r)
		return
	}
	writeJSON(w, http.StatusCreated, created)
}

type completeServiceRequestBody struct {
	OperatorID     uuid.UUID `json:"operator_id"`
	ResultMediaURL string    `json:"result_media_url"`
}

func (h *Handler) handleCompleteServiceRequest(w http.ResponseWriter, r *http.Request) {
	reqID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httperr.BadRequest(w, r, "Invalid service request UUID", nil)
		return
	}
	var req completeServiceRequestBody
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httperr.BadRequest(w, r, "Invalid request body", nil)
		return
	}
	if req.OperatorID == uuid.Nil || strings.TrimSpace(req.ResultMediaURL) == "" {
		httperr.BadRequest(w, r, "operator_id and result_media_url are required", nil)
		return
	}
	res, err := h.service.CompleteServiceRequest(r.Context(), reqID, req.OperatorID, strings.TrimSpace(req.ResultMediaURL))
	if err != nil {
		if errors.Is(err, ErrServiceRequestNotFound) {
			httperr.NotFound(w, r, "Service request not found")
			return
		}
		httperr.InternalServerError(w, r)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (h *Handler) handleGetClientSettings(w http.ResponseWriter, r *http.Request) {
	member, ok := h.resolvePortalMember(w, r)
	if !ok {
		return
	}
	settings, err := h.service.GetCompanySettings(r.Context(), member.CompanyID)
	if err != nil {
		httperr.InternalServerError(w, r)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"settings":   settings,
		"my_role":    member.Role,
		"permission": member.Permission,
	})
}

func (h *Handler) handleUpdateClientSettings(w http.ResponseWriter, r *http.Request) {
	member, ok := h.resolvePortalMember(w, r)
	if !ok {
		return
	}
	if !CanWrite(member.Permission) {
		httperr.Forbidden(w, r, "Insufficient corporate permission to modify organization settings")
		return
	}
	var req UpdateCompanySettingsInput
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httperr.BadRequest(w, r, "Invalid request body", nil)
		return
	}
	updated, err := h.service.UpdateCompanySettings(r.Context(), member.CompanyID, req)
	if err != nil {
		httperr.InternalServerError(w, r)
		return
	}
	writeJSON(w, http.StatusOK, updated)
}

func (h *Handler) handleListClientMembers(w http.ResponseWriter, r *http.Request) {
	member, ok := h.resolvePortalMember(w, r)
	if !ok {
		return
	}
	members, err := h.service.ListCompanyMembers(r.Context(), member.CompanyID)
	if err != nil {
		httperr.InternalServerError(w, r)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": members})
}

func (h *Handler) handleAddClientMember(w http.ResponseWriter, r *http.Request) {
	member, ok := h.resolvePortalMember(w, r)
	if !ok {
		return
	}
	if !CanAdmin(member.Permission) {
		httperr.Forbidden(w, r, "Only corporate admins can invite or manage ESG team members")
		return
	}
	var req addMemberRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httperr.BadRequest(w, r, "Invalid request body", nil)
		return
	}
	if strings.TrimSpace(req.FullName) == "" || strings.TrimSpace(req.Email) == "" {
		httperr.BadRequest(w, r, "full_name and email are required", nil)
		return
	}
	created, err := h.service.AddCompanyMember(r.Context(), member.CompanyID, req.FullName, req.Email, req.Role, req.Perm)
	if err != nil {
		httperr.InternalServerError(w, r)
		return
	}
	writeJSON(w, http.StatusCreated, created)
}

func writeJSON(w http.ResponseWriter, status int, data any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(data)
}
