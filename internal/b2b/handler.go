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
		protected.Post("/v1/admin/b2b/service-requests/{id}/complete", h.handleAdminCompleteServiceRequest)
	})

	r.Group(func(portal chi.Router) {
		portal.Use(userMiddleware)

		// B2B Client Web Portal (strictly tenant-scoped & RBAC-enforced)
		portal.Get("/v1/b2b/dashboard", h.handleGetClientDashboard)
		portal.Get("/v1/b2b/packages", h.handleListPackages)
		portal.Get("/v1/b2b/contracts", h.handleListClientContracts)
		portal.Get("/v1/b2b/invoices", h.handleListClientInvoices)
		portal.Get("/v1/b2b/metrics", h.handleListClientMetrics)
		portal.Get("/v1/b2b/metrics/export", h.handleExportClientMetricsCSV)
		portal.Get("/v1/b2b/reports", h.handleListClientReports)
		portal.Post("/v1/b2b/reports/generate", h.handleGenerateClientReport)
		portal.Get("/v1/b2b/reports/{id}/download", h.handleDownloadClientReport)
		portal.Patch("/v1/b2b/reports/{id}/auditor-status", h.handleClientUpdateReportStatus)
		portal.Get("/v1/b2b/visual-proof", h.handleGetClientVisualProof)
		portal.Get("/v1/b2b/surveys", h.handleListClientSurveys)
		portal.Get("/v1/b2b/media-archive.zip", h.handleDownloadClientMediaArchive)
		portal.Get("/v1/b2b/brand-assets", h.handleGetClientBrandAssets)
		portal.Patch("/v1/b2b/frames/{id}/plaque", h.handleUpdateClientFramePlaque)
		portal.Get("/v1/b2b/pr-kit", h.handleDownloadClientPRKit)
		portal.Get("/v1/b2b/service-requests", h.handleListClientServiceRequests)
		portal.Post("/v1/b2b/service-requests", h.handleCreateClientServiceRequest)
		portal.Get("/v1/b2b/settings", h.handleGetClientSettings)
		portal.Patch("/v1/b2b/settings", h.handleUpdateClientSettings)
		portal.Get("/v1/b2b/members", h.handleListClientMembers)
		portal.Post("/v1/b2b/members", h.handleInviteClientMember)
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
	ID               uuid.UUID `json:"id"`
	CompanyID        uuid.UUID `json:"company_id"`
	FiscalYear       int32     `json:"fiscal_year"`
	FiscalQuarter    int32     `json:"fiscal_quarter"`
	AuditorStatus    string    `json:"auditor_status"`
	ChapterPdfURL    *string   `json:"chapter_pdf_url"`
	RawDatasetCsvURL *string   `json:"raw_dataset_csv_url"`
	CreatedAt        string    `json:"created_at"`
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
		ID:               rep.ID,
		CompanyID:        rep.CompanyID,
		FiscalYear:       rep.FiscalYear,
		FiscalQuarter:    rep.FiscalQuarter,
		AuditorStatus:    string(rep.AuditorStatus),
		ChapterPdfURL:    pdf,
		RawDatasetCsvURL: csv,
		CreatedAt:        rep.CreatedAt.Time.Format(time.RFC3339),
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
	if !CanReadB2BPortal(member) {
		httperr.Forbidden(w, r, "Corporate member does not have portal access")
		return nil, false
	}
	return member, true
}

func (h *Handler) handleGetClientDashboard(w http.ResponseWriter, r *http.Request) {
	member, ok := h.resolvePortalMember(w, r)
	if !ok {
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
	member, ok := h.resolvePortalMember(w, r)
	if !ok {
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

func (h *Handler) handleListClientMetrics(w http.ResponseWriter, r *http.Request) {
	member, ok := h.resolvePortalMember(w, r)
	if !ok {
		return
	}

	var yearPtr *int32
	if rawYear := strings.TrimSpace(r.URL.Query().Get("fiscal_year")); rawYear != "" {
		yr, err := strconv.Atoi(rawYear)
		if err != nil || yr < 2000 || yr > 2100 {
			httperr.BadRequest(w, r, "Invalid fiscal_year parameter", nil)
			return
		}
		y32 := int32(yr)
		yearPtr = &y32
	}

	metrics, err := h.service.ListESGMetrics(r.Context(), member.CompanyID, yearPtr)
	if err != nil {
		httperr.InternalServerError(w, r)
		return
	}
	if metrics == nil {
		metrics = []store.EsgBiodiversityMetrics{}
	}

	sroi, _ := h.service.CalculateSROI(r.Context(), member.CompanyID)
	writeJSON(w, http.StatusOK, map[string]any{
		"company_id": member.CompanyID,
		"sroi":       sroi,
		"items":      metrics,
	})
}

func (h *Handler) handleExportClientMetricsCSV(w http.ResponseWriter, r *http.Request) {
	member, ok := h.resolvePortalMember(w, r)
	if !ok {
		return
	}

	var yearPtr *int32
	if rawYear := strings.TrimSpace(r.URL.Query().Get("fiscal_year")); rawYear != "" {
		if yr, err := strconv.Atoi(rawYear); err == nil && yr >= 2000 && yr <= 2100 {
			y32 := int32(yr)
			yearPtr = &y32
		}
	}

	metrics, err := h.service.ListESGMetrics(r.Context(), member.CompanyID, yearPtr)
	if err != nil {
		httperr.InternalServerError(w, r)
		return
	}

	csvBytes, err := GenerateMetricsCSV(metrics)
	if err != nil {
		httperr.InternalServerError(w, r)
		return
	}

	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="bioverse-esg-metrics-%s.csv"`, member.CompanyID.String()[:8]))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(csvBytes)
}

type clientGenerateReportRequest struct {
	Title         string `json:"title"`
	FiscalYear    int32  `json:"fiscal_year"`
	FiscalQuarter int32  `json:"fiscal_quarter"`
}

func (h *Handler) handleGenerateClientReport(w http.ResponseWriter, r *http.Request) {
	member, ok := h.resolvePortalMember(w, r)
	if !ok {
		return
	}
	if !CanGenerateESGReport(member) {
		httperr.Forbidden(w, r, "Insufficient B2B role or permission to generate ESG reports")
		return
	}

	var req clientGenerateReportRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httperr.BadRequest(w, r, "Invalid request body", nil)
		return
	}
	if req.FiscalYear < 2000 || req.FiscalYear > 2100 || req.FiscalQuarter < 1 || req.FiscalQuarter > 4 {
		httperr.BadRequest(w, r, "fiscal_year and fiscal_quarter (1-4) are required", nil)
		return
	}
	title := strings.TrimSpace(req.Title)
	if title == "" {
		title = fmt.Sprintf("ESG Biodiversity Audit Report Q%d %d", req.FiscalQuarter, req.FiscalYear)
	}

	memID := member.ID
	rep, err := h.service.GenerateESGAuditReport(r.Context(), member.CompanyID, &memID, title, req.FiscalYear, req.FiscalQuarter, "", "")
	if err != nil {
		httperr.InternalServerError(w, r)
		return
	}

	writeJSON(w, http.StatusCreated, map[string]any{
		"report": toEsgReportDTO(*rep),
		"download_urls": map[string]string{
			"pdf": fmt.Sprintf("/v1/b2b/reports/%s/download?format=pdf", rep.ID),
			"csv": fmt.Sprintf("/v1/b2b/reports/%s/download?format=csv", rep.ID),
			"zip": fmt.Sprintf("/v1/b2b/reports/%s/download?format=zip", rep.ID),
		},
	})
}

func (h *Handler) handleDownloadClientReport(w http.ResponseWriter, r *http.Request) {
	member, ok := h.resolvePortalMember(w, r)
	if !ok {
		return
	}

	reportID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httperr.BadRequest(w, r, "Invalid report UUID", nil)
		return
	}

	bundle, err := h.service.BuildESGReportBundle(r.Context(), member.CompanyID, reportID)
	if err != nil {
		if errors.Is(err, ErrReportNotFound) {
			httperr.NotFound(w, r, "ESG audit report not found")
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
	case "pdf":
		data, err := GenerateESGAuditPDF(*bundle)
		if err != nil {
			httperr.InternalServerError(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/pdf")
		w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="esg-report-Q%d-%d.pdf"`, bundle.Report.FiscalQuarter, bundle.Report.FiscalYear))
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(data)
	case "csv":
		data, err := GenerateMetricsCSV(bundle.Metrics)
		if err != nil {
			httperr.InternalServerError(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/csv; charset=utf-8")
		w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="esg-metrics-Q%d-%d.csv"`, bundle.Report.FiscalQuarter, bundle.Report.FiscalYear))
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(data)
	case "zip":
		data, err := GenerateESGAuditZIP(*bundle)
		if err != nil {
			httperr.InternalServerError(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/zip")
		w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="esg-audit-package-Q%d-%d.zip"`, bundle.Report.FiscalQuarter, bundle.Report.FiscalYear))
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(data)
	default:
		httperr.BadRequest(w, r, "format must be one of pdf, csv, or zip", nil)
	}
}

func (h *Handler) handleGetClientVisualProof(w http.ResponseWriter, r *http.Request) {
	member, ok := h.resolvePortalMember(w, r)
	if !ok {
		return
	}

	limit, offset := parseLimitOffset(r)
	resp, err := h.service.GetVisualProof(r.Context(), member.CompanyID, limit, offset)
	if err != nil {
		httperr.InternalServerError(w, r)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (h *Handler) handleDownloadClientMediaArchive(w http.ResponseWriter, r *http.Request) {
	member, ok := h.resolvePortalMember(w, r)
	if !ok {
		return
	}

	comp, err := h.service.GetCompany(r.Context(), member.CompanyID)
	if err != nil {
		httperr.InternalServerError(w, r)
		return
	}
	proof, err := h.service.GetVisualProof(r.Context(), member.CompanyID, 200, 0)
	if err != nil {
		httperr.InternalServerError(w, r)
		return
	}

	zipBytes, err := GenerateMediaArchiveZIP(comp.LegalName, proof.Evidences, proof.Telemetry)
	if err != nil {
		httperr.InternalServerError(w, r)
		return
	}

	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="bioverse-media-archive-%s.zip"`, member.CompanyID.String()[:8]))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(zipBytes)
}

func (h *Handler) handleGetClientBrandAssets(w http.ResponseWriter, r *http.Request) {
	member, ok := h.resolvePortalMember(w, r)
	if !ok {
		return
	}

	resp, err := h.service.GetBrandAssets(r.Context(), member.CompanyID)
	if err != nil {
		httperr.InternalServerError(w, r)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (h *Handler) handleDownloadClientPRKit(w http.ResponseWriter, r *http.Request) {
	member, ok := h.resolvePortalMember(w, r)
	if !ok {
		return
	}

	comp, err := h.service.GetCompany(r.Context(), member.CompanyID)
	if err != nil {
		httperr.InternalServerError(w, r)
		return
	}
	brand, err := h.service.GetBrandAssets(r.Context(), member.CompanyID)
	if err != nil {
		httperr.InternalServerError(w, r)
		return
	}
	sroi, _ := h.service.CalculateSROI(r.Context(), member.CompanyID)

	zipBytes, err := GeneratePRKitZIP(*comp, brand.Frames, brand.PRAssets, sroi)
	if err != nil {
		httperr.InternalServerError(w, r)
		return
	}

	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="bioverse-pr-kit-%s.zip"`, member.CompanyID.String()[:8]))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(zipBytes)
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

type createServiceRequestPayload struct {
	SpiderFrameID uuid.UUID         `json:"spider_frame_id"`
	RequestType   store.RequestType `json:"request_type"`
	AgreedFeeIDR  decimal.Decimal   `json:"agreed_fee_idr,omitempty"`
	ScheduledDate string            `json:"scheduled_date,omitempty"`
}

func (h *Handler) handleCreateClientServiceRequest(w http.ResponseWriter, r *http.Request) {
	member, ok := h.resolvePortalMember(w, r)
	if !ok {
		return
	}
	if !CanCreateServiceRequest(member) {
		httperr.Forbidden(w, r, "Insufficient B2B role or permission to create field service requests")
		return
	}

	var req createServiceRequestPayload
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httperr.BadRequest(w, r, "Invalid request body", nil)
		return
	}
	if req.SpiderFrameID == uuid.Nil || req.RequestType == "" {
		httperr.BadRequest(w, r, "spider_frame_id and request_type are required", nil)
		return
	}

	var schedDate *time.Time
	if s := strings.TrimSpace(req.ScheduledDate); s != "" {
		parsed, err := time.Parse("2006-01-02", s)
		if err != nil {
			httperr.BadRequest(w, r, "Invalid scheduled_date format (YYYY-MM-DD)", nil)
			return
		}
		schedDate = &parsed
	}

	rec, err := h.service.CreateServiceRequest(r.Context(), member.CompanyID, member.ID, CreateServiceRequestInput{
		SpiderFrameID: req.SpiderFrameID,
		RequestType:   req.RequestType,
		AgreedFeeIDR:  req.AgreedFeeIDR,
		ScheduledDate: schedDate,
	})
	if err != nil {
		if errors.Is(err, ErrFrameNotOwnedByCompany) {
			httperr.Forbidden(w, r, "Spider frame does not belong to your company")
			return
		}
		httperr.InternalServerError(w, r)
		return
	}
	writeJSON(w, http.StatusCreated, rec)
}

type completeServiceRequestPayload struct {
	AssignedOperatorID *uuid.UUID `json:"assigned_operator_id,omitempty"`
	ResultMediaURL     string     `json:"result_media_url,omitempty"`
}

func (h *Handler) handleAdminCompleteServiceRequest(w http.ResponseWriter, r *http.Request) {
	reqID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httperr.BadRequest(w, r, "Invalid service request UUID", nil)
		return
	}

	var req completeServiceRequestPayload
	_ = json.NewDecoder(r.Body).Decode(&req)

	rec, err := h.service.CompleteServiceRequest(r.Context(), reqID, req.AssignedOperatorID, req.ResultMediaURL)
	if err != nil {
		if errors.Is(err, ErrServiceRequestNotFound) {
			httperr.NotFound(w, r, "Field service request not found")
			return
		}
		httperr.InternalServerError(w, r)
		return
	}
	writeJSON(w, http.StatusOK, rec)
}

func (h *Handler) handleGetClientSettings(w http.ResponseWriter, r *http.Request) {
	member, ok := h.resolvePortalMember(w, r)
	if !ok {
		return
	}

	comp, err := h.service.GetCompany(r.Context(), member.CompanyID)
	if err != nil {
		httperr.InternalServerError(w, r)
		return
	}
	writeJSON(w, http.StatusOK, comp)
}

type updateClientSettingsRequest struct {
	MandatoryFramework            *string          `json:"mandatory_framework,omitempty"`
	BiodiversityStandard          *string          `json:"biodiversity_standard,omitempty"`
	ReportingFrequency            *string          `json:"reporting_frequency,omitempty"`
	ExportFormat                  *string          `json:"export_format,omitempty"`
	ExternalAuditorDirectAccess   *bool            `json:"external_auditor_direct_access,omitempty"`
	AnnualFragmentTarget          *int32           `json:"annual_fragment_target,omitempty"`
	TargetSROIRatio               *decimal.Decimal `json:"target_sroi_ratio,omitempty"`
	DefaultPlaqueInscriptionText  *string          `json:"default_plaque_inscription_text,omitempty"`
	PublicTransparencyFeedEnabled *bool            `json:"public_transparency_feed_enabled,omitempty"`
	SendMonthlyCleaningCert       *bool            `json:"send_monthly_cleaning_cert,omitempty"`
}

func (h *Handler) handleUpdateClientSettings(w http.ResponseWriter, r *http.Request) {
	member, ok := h.resolvePortalMember(w, r)
	if !ok {
		return
	}
	if !CanManageCompanySettings(member) {
		httperr.Forbidden(w, r, "Only corporate admins can modify company settings")
		return
	}

	var req updateClientSettingsRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httperr.BadRequest(w, r, "Invalid request body", nil)
		return
	}

	updated, err := h.service.UpdateCompanySettings(r.Context(), member.CompanyID, UpdateCompanySettingsInput{
		MandatoryFramework:            req.MandatoryFramework,
		BiodiversityStandard:          req.BiodiversityStandard,
		ReportingFrequency:            req.ReportingFrequency,
		ExportFormat:                  req.ExportFormat,
		ExternalAuditorDirectAccess:   req.ExternalAuditorDirectAccess,
		AnnualFragmentTarget:          req.AnnualFragmentTarget,
		TargetSROIRatio:               req.TargetSROIRatio,
		DefaultPlaqueInscriptionText:  req.DefaultPlaqueInscriptionText,
		PublicTransparencyFeedEnabled: req.PublicTransparencyFeedEnabled,
		SendMonthlyCleaningCert:       req.SendMonthlyCleaningCert,
	})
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
	if !CanViewB2BMembers(member) {
		httperr.Forbidden(w, r, "Insufficient B2B role to list corporate members")
		return
	}

	members, err := h.service.ListCompanyMembers(r.Context(), member.CompanyID)
	if err != nil {
		httperr.InternalServerError(w, r)
		return
	}
	if members == nil {
		members = []store.CompanyMembers{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": members})
}

func (h *Handler) handleInviteClientMember(w http.ResponseWriter, r *http.Request) {
	member, ok := h.resolvePortalMember(w, r)
	if !ok {
		return
	}
	if !CanManageCompanySettings(member) {
		httperr.Forbidden(w, r, "Only corporate admins can invite or add members")
		return
	}

	var req addMemberRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httperr.BadRequest(w, r, "Invalid request body", nil)
		return
	}
	if strings.TrimSpace(req.FullName) == "" || strings.TrimSpace(req.Email) == "" || req.Role == "" {
		httperr.BadRequest(w, r, "full_name, email, and role are required", nil)
		return
	}
	perm := req.Perm
	if perm == "" {
		if req.Role == store.B2bRoleExternalAuditor || req.Role == store.B2bRoleViewer {
			perm = store.B2bPermissionViewOnly
		} else {
			perm = store.B2bPermissionEdit
		}
	}
	// Enforce read-only permission invariant for external auditors and viewers
	if req.Role == store.B2bRoleExternalAuditor || req.Role == store.B2bRoleViewer {
		perm = store.B2bPermissionViewOnly
	}

	added, err := h.service.AddCompanyMember(r.Context(), member.CompanyID, strings.TrimSpace(req.FullName), strings.TrimSpace(req.Email), req.Role, perm)
	if err != nil {
		httperr.InternalServerError(w, r)
		return
	}
	writeJSON(w, http.StatusCreated, added)
}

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

func writeJSON(w http.ResponseWriter, status int, data any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(data)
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
	if _, err := h.service.BuildESGReportBundle(r.Context(), member.CompanyID, reportID); err != nil {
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
