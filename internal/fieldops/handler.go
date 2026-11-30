package fieldops

import (
	"encoding/base64"
	"encoding/json"
	"errors"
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

// Handler serves HTTP endpoints for field operations and payouts.
type Handler struct {
	service *Service
}

// NewHandler constructs a fieldops HTTP handler.
func NewHandler(svc *Service) *Handler {
	return &Handler{service: svc}
}

// RegisterRoutes mounts fieldops endpoints restricted to administrators.
func (h *Handler) RegisterRoutes(r chi.Router, adminMiddleware func(http.Handler) http.Handler) {
	r.Group(func(admin chi.Router) {
		admin.Use(adminMiddleware)

		// Operations routes (operators, work-logs, media, telemetry): super_admin, operations, finance
		admin.Group(func(ops chi.Router) {
			ops.Use(identity.RequireAdminRole("super_admin", "operations", "finance"))
			ops.Post("/v1/admin/fieldops/operators", h.handleRegisterOperator)
			ops.Get("/v1/admin/fieldops/operators/{id}", h.handleGetOperator)
			ops.Post("/v1/admin/fieldops/work-logs", h.handleRecordWorkLog)
			ops.Post("/v1/admin/fieldops/media", h.handleRecordMedia)
			ops.Post("/v1/admin/fieldops/telemetry", h.handleRecordTelemetry)
			ops.Get("/v1/admin/fieldops/telemetry", h.handleListTelemetry)
			ops.Post("/v1/admin/fieldops/community-groups", h.handleCreateCommunityGroup)
			ops.Get("/v1/admin/fieldops/community-groups", h.handleListCommunityGroups)
			ops.Post("/v1/admin/fieldops/surveys", h.handleRecordSurvey)
			ops.Get("/v1/admin/fieldops/surveys", h.handleListSurveys)
		})

		// Financial payout routes: super_admin, finance
		admin.Group(func(fin chi.Router) {
			fin.Use(identity.RequireAdminRole("super_admin", "finance"))
			fin.Post("/v1/admin/fieldops/payouts", h.handleCreatePayout)
			fin.Post("/v1/admin/fieldops/payouts/{id}/approve", h.handleApprovePayout)
			fin.Post("/v1/admin/fieldops/payouts/{id}/disburse", h.handleDisbursePayout)
		})
	})
}

type operatorResponse struct {
	ID                    uuid.UUID                   `json:"id"`
	ZoneID                uuid.UUID                   `json:"zone_id"`
	GroupID               *uuid.UUID                  `json:"group_id,omitempty"`
	VerifiedByAdminID     *uuid.UUID                  `json:"verified_by_admin_id,omitempty"`
	FullName              string                      `json:"full_name"`
	CanLogin              bool                        `json:"can_login"`
	Email                 *string                     `json:"email,omitempty"`
	PhoneNumber           string                      `json:"phone_number"`
	OperatorRole          store.OperatorRole          `json:"operator_role"`
	KycStatus             store.KycVerificationStatus `json:"kyc_status"`
	BankCode              *string                     `json:"bank_code,omitempty"`
	BankAccountHolder     *string                     `json:"bank_account_holder,omitempty"`
	RatePerPlantingIDR    decimal.Decimal             `json:"rate_per_planting_idr"`
	RatePerMaintenanceIDR decimal.Decimal             `json:"rate_per_maintenance_idr"`
	IsActive              bool                        `json:"is_active"`
	CreatedAt             string                      `json:"created_at"`
}

func toOperatorResponse(op *store.FieldOperators) operatorResponse {
	var groupID *uuid.UUID
	if op.GroupID.Valid {
		g := uuid.UUID(op.GroupID.Bytes)
		groupID = &g
	}
	var verifiedBy *uuid.UUID
	if op.VerifiedByAdminID.Valid {
		v := uuid.UUID(op.VerifiedByAdminID.Bytes)
		verifiedBy = &v
	}
	var email *string
	if op.Email.Valid && op.Email.String != "" {
		email = &op.Email.String
	}
	var bankCode *string
	if op.BankCode.Valid && op.BankCode.String != "" {
		bankCode = &op.BankCode.String
	}
	var holder *string
	if op.BankAccountHolder.Valid && op.BankAccountHolder.String != "" {
		holder = &op.BankAccountHolder.String
	}

	return operatorResponse{
		ID:                    op.ID,
		ZoneID:                op.ZoneID,
		GroupID:               groupID,
		VerifiedByAdminID:     verifiedBy,
		FullName:              op.FullName,
		CanLogin:              op.CanLogin,
		Email:                 email,
		PhoneNumber:           op.PhoneNumber,
		OperatorRole:          op.OperatorRole,
		KycStatus:             op.KycStatus,
		BankCode:              bankCode,
		BankAccountHolder:     holder,
		RatePerPlantingIDR:    decimalutil.FromNumeric(op.RatePerPlantingIdr),
		RatePerMaintenanceIDR: decimalutil.FromNumeric(op.RatePerMaintenanceIdr),
		IsActive:              op.IsActive,
		CreatedAt:             op.CreatedAt.Time.Format(time.RFC3339),
	}
}

type registerOperatorRequest struct {
	ZoneID                uuid.UUID          `json:"zone_id"`
	GroupID               *uuid.UUID         `json:"group_id,omitempty"`
	FullName              string             `json:"full_name"`
	PhoneNumber           string             `json:"phone_number"`
	Email                 string             `json:"email"`
	OperatorRole          store.OperatorRole `json:"operator_role"`
	NIK                   string             `json:"nik"`
	NationalIDNIK         string             `json:"national_id_nik,omitempty"`
	BankCode              string             `json:"bank_code"`
	BankAccountNumber     string             `json:"bank_account_number"`
	BankAccountHolder     string             `json:"bank_account_holder"`
	BankAccountHolderName string             `json:"bank_account_holder_name,omitempty"`
	RatePerPlantingIDR    decimal.Decimal    `json:"rate_per_planting_idr"`
	RatePerMaintenanceIDR decimal.Decimal    `json:"rate_per_maintenance_idr"`
}

func (h *Handler) handleRegisterOperator(w http.ResponseWriter, r *http.Request) {
	var req registerOperatorRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httperr.BadRequest(w, r, "Invalid request body", nil)
		return
	}
	nik := strings.TrimSpace(req.NationalIDNIK)
	if nik == "" {
		nik = strings.TrimSpace(req.NIK)
	}
	holder := strings.TrimSpace(req.BankAccountHolderName)
	if holder == "" {
		holder = strings.TrimSpace(req.BankAccountHolder)
	}

	if req.FullName == "" || nik == "" || req.PhoneNumber == "" {
		httperr.BadRequest(w, r, "full_name, national_id_nik, and phone_number are required", nil)
		return
	}

	op, err := h.service.RegisterOperator(r.Context(), RegisterOperatorInput{
		ZoneID:                req.ZoneID,
		GroupID:               req.GroupID,
		FullName:              req.FullName,
		PhoneNumber:           req.PhoneNumber,
		Email:                 req.Email,
		OperatorRole:          req.OperatorRole,
		NIK:                   nik,
		BankCode:              req.BankCode,
		BankAccountNumber:     req.BankAccountNumber,
		BankAccountHolder:     holder,
		RatePerPlantingIDR:    req.RatePerPlantingIDR,
		RatePerMaintenanceIDR: req.RatePerMaintenanceIDR,
	})
	if err != nil {
		if errors.Is(err, ErrDuplicateNIK) {
			httperr.Conflict(w, r, "Operator with this NIK already registered")
			return
		}
		httperr.InternalServerError(w, r)
		return
	}

	writeJSON(w, http.StatusCreated, toOperatorResponse(op))
}

func (h *Handler) handleGetOperator(w http.ResponseWriter, r *http.Request) {
	idStr := chi.URLParam(r, "id")
	opID, err := uuid.Parse(idStr)
	if err != nil {
		httperr.BadRequest(w, r, "Invalid operator UUID", nil)
		return
	}

	op, err := h.service.GetOperator(r.Context(), opID)
	if err != nil {
		if errors.Is(err, ErrOperatorNotFound) {
			httperr.NotFound(w, r, "Field operator not found")
			return
		}
		httperr.InternalServerError(w, r)
		return
	}

	writeJSON(w, http.StatusOK, toOperatorResponse(op))
}

type recordWorkLogRequest struct {
	OperatorID      uuid.UUID              `json:"operator_id"`
	ProjectID       uuid.UUID              `json:"project_id"`
	SpiderFrameID   *uuid.UUID             `json:"spider_frame_id,omitempty"`
	CoralFragmentID *uuid.UUID             `json:"coral_fragment_id,omitempty"`
	TaskType        store.OperatorTaskType `json:"task_type"`
	UnitsCompleted  int32                  `json:"units_completed"`
	FeeEarnedIDR    decimal.Decimal        `json:"fee_earned_idr"`
	ProofImageURL   string                 `json:"proof_image_url"`
	ProofObjectKey  string                 `json:"proof_object_key,omitempty"`
	WorkDate        *time.Time             `json:"work_date,omitempty"`
}

func (h *Handler) handleRecordWorkLog(w http.ResponseWriter, r *http.Request) {
	var req recordWorkLogRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httperr.BadRequest(w, r, "Invalid request body", nil)
		return
	}
	proofKey := strings.TrimSpace(req.ProofObjectKey)
	if proofKey == "" {
		proofKey = strings.TrimSpace(req.ProofImageURL)
	}

	if req.OperatorID == uuid.Nil || req.ProjectID == uuid.Nil || proofKey == "" {
		httperr.BadRequest(w, r, "operator_id, project_id, and proof_object_key are required", nil)
		return
	}

	workDate := time.Now().UTC()
	if req.WorkDate != nil && !req.WorkDate.IsZero() {
		workDate = *req.WorkDate
	}

	log, err := h.service.RecordWorkLog(r.Context(), RecordWorkLogInput{
		OperatorID:      req.OperatorID,
		ProjectID:       req.ProjectID,
		SpiderFrameID:   req.SpiderFrameID,
		CoralFragmentID: req.CoralFragmentID,
		TaskType:        req.TaskType,
		UnitsCompleted:  req.UnitsCompleted,
		FeeEarnedIDR:    req.FeeEarnedIDR,
		ProofImageURL:   proofKey,
		WorkDate:        workDate,
	})
	if err != nil {
		httperr.InternalServerError(w, r)
		return
	}

	writeJSON(w, http.StatusCreated, log)
}

type recordMediaRequest struct {
	ProjectID       uuid.UUID       `json:"project_id"`
	SpiderFrameID   *uuid.UUID      `json:"spider_frame_id,omitempty"`
	CoralFragmentID *uuid.UUID      `json:"coral_fragment_id,omitempty"`
	CompanyID       *uuid.UUID      `json:"company_id,omitempty"`
	MilestoneMonth  int32           `json:"milestone_month"`
	MilestoneTitle  string          `json:"milestone_title"`
	MediaURL        string          `json:"media_url"`
	Latitude        decimal.Decimal `json:"latitude"`
	Longitude       decimal.Decimal `json:"longitude"`
	DepthMeters     decimal.Decimal `json:"depth_meters"`
	CapturedAt      *time.Time      `json:"captured_at,omitempty"`
	Notes           *string         `json:"notes,omitempty"`
	ImageBase64     string          `json:"image_base64,omitempty"`
}

func (h *Handler) handleRecordMedia(w http.ResponseWriter, r *http.Request) {
	var req recordMediaRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httperr.BadRequest(w, r, "Invalid request body", nil)
		return
	}

	capturedAt := time.Now().UTC()
	if req.CapturedAt != nil && !req.CapturedAt.IsZero() {
		capturedAt = *req.CapturedAt
	}

	notes := ""
	if req.Notes != nil {
		notes = *req.Notes
	}

	var exifBytes []byte
	if b64 := strings.TrimSpace(req.ImageBase64); b64 != "" {
		if idx := strings.Index(b64, ","); idx != -1 {
			b64 = b64[idx+1:]
		}
		if decoded, err := base64.StdEncoding.DecodeString(b64); err == nil {
			exifBytes = decoded
		}
	}

	ev, err := h.service.RecordMediaEvidence(r.Context(), RecordMediaEvidenceInput{
		ProjectID:       req.ProjectID,
		SpiderFrameID:   req.SpiderFrameID,
		CoralFragmentID: req.CoralFragmentID,
		CompanyID:       req.CompanyID,
		MilestoneMonth:  req.MilestoneMonth,
		MilestoneTitle:  req.MilestoneTitle,
		MediaURL:        req.MediaURL,
		Latitude:        req.Latitude,
		Longitude:       req.Longitude,
		DepthMeters:     req.DepthMeters,
		CapturedAt:      capturedAt,
		Notes:           notes,
		EXIFBytes:       exifBytes,
	})
	if err != nil {
		if errors.Is(err, ErrInvalidMilestoneMonth) {
			httperr.BadRequest(w, r, "milestone_month must be 1, 3, or 6", nil)
			return
		}
		httperr.InternalServerError(w, r)
		return
	}

	writeJSON(w, http.StatusCreated, ev)
}

type recordTelemetryRequest struct {
	ZoneID                  uuid.UUID       `json:"zone_id"`
	SpiderFrameID           *uuid.UUID      `json:"spider_frame_id,omitempty"`
	RecordedByOperatorID    *uuid.UUID      `json:"recorded_by_operator_id,omitempty"`
	WaterTemperatureCelsius decimal.Decimal `json:"water_temperature_celsius"`
	TemperatureStatus       string          `json:"temperature_status,omitempty"`
	SalinityPSU             decimal.Decimal `json:"salinity_psu"`
	VisibilityMeters        decimal.Decimal `json:"visibility_meters"`
	CameraStationCode       string          `json:"camera_station_code,omitempty"`
	RecordedAt              *time.Time      `json:"recorded_at,omitempty"`
}

type telemetryDTO struct {
	ID                      uuid.UUID  `json:"id"`
	ZoneID                  uuid.UUID  `json:"zone_id"`
	SpiderFrameID           *uuid.UUID `json:"spider_frame_id,omitempty"`
	WaterTemperatureCelsius string     `json:"water_temperature_celsius"`
	TemperatureStatus       string     `json:"temperature_status,omitempty"`
	SalinityPSU             string     `json:"salinity_psu"`
	VisibilityMeters        string     `json:"visibility_meters"`
	CameraStationCode       string     `json:"camera_station_code,omitempty"`
	RecordedAt              string     `json:"recorded_at"`
	CreatedAt               string     `json:"created_at"`
}

func toTelemetryDTO(rec store.SubseaTelemetryLogs) telemetryDTO {
	var frameID *uuid.UUID
	if rec.SpiderFrameID.Valid {
		f := uuid.UUID(rec.SpiderFrameID.Bytes)
		frameID = &f
	}
	return telemetryDTO{
		ID:                      rec.ID,
		ZoneID:                  rec.ZoneID,
		SpiderFrameID:           frameID,
		WaterTemperatureCelsius: decimalutil.FromNumeric(rec.WaterTemperatureCelsius).StringFixed(2),
		TemperatureStatus:       rec.TemperatureStatus.String,
		SalinityPSU:             decimalutil.FromNumeric(rec.SalinityPsu).StringFixed(2),
		VisibilityMeters:        decimalutil.FromNumeric(rec.VisibilityMeters).StringFixed(2),
		CameraStationCode:       rec.CameraStationCode.String,
		RecordedAt:              rec.RecordedAt.Time.UTC().Format(time.RFC3339),
		CreatedAt:               rec.CreatedAt.Time.UTC().Format(time.RFC3339),
	}
}

func (h *Handler) handleRecordTelemetry(w http.ResponseWriter, r *http.Request) {
	var req recordTelemetryRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httperr.BadRequest(w, r, "Invalid request body", nil)
		return
	}
	if req.ZoneID == uuid.Nil {
		httperr.BadRequest(w, r, "zone_id is required", nil)
		return
	}

	var adminIDPtr *uuid.UUID
	if adminID, ok := identity.GetAdminIDFromContext(r.Context()); ok {
		adminIDPtr = &adminID
	}

	recordedAt := time.Now().UTC()
	if req.RecordedAt != nil && !req.RecordedAt.IsZero() {
		recordedAt = *req.RecordedAt
	}

	rec, err := h.service.RecordSubseaTelemetry(r.Context(), RecordSubseaTelemetryInput{
		ZoneID:                  req.ZoneID,
		SpiderFrameID:           req.SpiderFrameID,
		RecordedByOperatorID:    req.RecordedByOperatorID,
		EnteredByAdminID:        adminIDPtr,
		WaterTemperatureCelsius: req.WaterTemperatureCelsius,
		TemperatureStatus:       strings.TrimSpace(req.TemperatureStatus),
		SalinityPSU:             req.SalinityPSU,
		VisibilityMeters:        req.VisibilityMeters,
		CameraStationCode:       strings.TrimSpace(req.CameraStationCode),
		RecordedAt:              recordedAt,
	})
	if err != nil {
		httperr.InternalServerError(w, r)
		return
	}

	writeJSON(w, http.StatusCreated, toTelemetryDTO(*rec))
}

func (h *Handler) handleListTelemetry(w http.ResponseWriter, r *http.Request) {
	var zoneID *uuid.UUID
	if rawZone := strings.TrimSpace(r.URL.Query().Get("zone_id")); rawZone != "" {
		parsed, err := uuid.Parse(rawZone)
		if err != nil {
			httperr.BadRequest(w, r, "Invalid zone_id UUID", nil)
			return
		}
		zoneID = &parsed
	}

	limit := int32(50)
	if rawLimit := strings.TrimSpace(r.URL.Query().Get("limit")); rawLimit != "" {
		if v, err := strconv.Atoi(rawLimit); err == nil && v > 0 && v <= 200 {
			limit = int32(v)
		}
	}
	offset := int32(0)
	if rawOffset := strings.TrimSpace(r.URL.Query().Get("offset")); rawOffset != "" {
		if v, err := strconv.Atoi(rawOffset); err == nil && v >= 0 {
			offset = int32(v)
		}
	}

	records, err := h.service.ListSubseaTelemetry(r.Context(), zoneID, limit, offset)
	if err != nil {
		httperr.InternalServerError(w, r)
		return
	}

	items := make([]telemetryDTO, len(records))
	for i, rec := range records {
		items[i] = toTelemetryDTO(rec)
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

type createPayoutRequest struct {
	OperatorID       uuid.UUID        `json:"operator_id"`
	PeriodStart      string           `json:"period_start"`
	PeriodEnd        string           `json:"period_end"`
	GrossAmountIDR   *decimal.Decimal `json:"gross_amount_idr,omitempty"`
	UnitsPlanted     *int32           `json:"units_planted,omitempty"`
	MaintenanceTasks *int32           `json:"maintenance_tasks,omitempty"`
}

type payoutBatchResponse struct {
	ID              string `json:"id"`
	OperatorID      string `json:"operator_id"`
	GrossAmountIDR  string `json:"gross_amount_idr"`
	TransferFeeIDR  string `json:"transfer_fee_idr"`
	NetDisbursedIDR string `json:"net_disbursed_idr"`
	Status          string `json:"status"`
	CreatedAt       string `json:"created_at"`
}

func toPayoutBatchResponse(p *store.OperatorPayouts) payoutBatchResponse {
	return payoutBatchResponse{
		ID:              p.ID.String(),
		OperatorID:      p.OperatorID.String(),
		GrossAmountIDR:  decimalutil.FromNumeric(p.GrossAmountIdr).StringFixed(2),
		TransferFeeIDR:  decimalutil.FromNumeric(p.TransferFeeIdr).StringFixed(2),
		NetDisbursedIDR: decimalutil.FromNumeric(p.NetDisbursedIdr).StringFixed(2),
		Status:          string(p.Status),
		CreatedAt:       p.CreatedAt.Time.Format(time.RFC3339),
	}
}

func (h *Handler) handleCreatePayout(w http.ResponseWriter, r *http.Request) {
	idempotencyKey := r.Header.Get("Idempotency-Key")

	var req createPayoutRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httperr.BadRequest(w, r, "Invalid request body", nil)
		return
	}
	if req.OperatorID == uuid.Nil {
		httperr.BadRequest(w, r, "operator_id is required", nil)
		return
	}

	start, err := time.Parse("2006-01-02", req.PeriodStart)
	if err != nil {
		httperr.BadRequest(w, r, "Invalid period_start format (YYYY-MM-DD)", nil)
		return
	}
	end, err := time.Parse("2006-01-02", req.PeriodEnd)
	if err != nil {
		httperr.BadRequest(w, r, "Invalid period_end format (YYYY-MM-DD)", nil)
		return
	}

	payout, err := h.service.CreatePayoutWithInput(r.Context(), CreatePayoutInput{
		IdempotencyKey:   idempotencyKey,
		OperatorID:       req.OperatorID,
		PeriodStart:      start,
		PeriodEnd:        end,
		GrossAmountIDR:   req.GrossAmountIDR,
		UnitsPlanted:     req.UnitsPlanted,
		MaintenanceTasks: req.MaintenanceTasks,
	})
	if err != nil {
		if errors.Is(err, ErrOperatorNotFound) {
			httperr.NotFound(w, r, "Field operator not found")
			return
		}
		httperr.InternalServerError(w, r)
		return
	}

	writeJSON(w, http.StatusCreated, toPayoutBatchResponse(payout))
}

func (h *Handler) handleApprovePayout(w http.ResponseWriter, r *http.Request) {
	idStr := chi.URLParam(r, "id")
	payoutID, err := uuid.Parse(idStr)
	if err != nil {
		httperr.BadRequest(w, r, "Invalid payout UUID", nil)
		return
	}

	var adminIDPtr *uuid.UUID
	if adminID, ok := identity.GetAdminIDFromContext(r.Context()); ok {
		adminIDPtr = &adminID
	}

	payout, err := h.service.ApprovePayout(r.Context(), payoutID, adminIDPtr)
	if err != nil {
		if errors.Is(err, ErrPayoutNotFound) {
			httperr.NotFound(w, r, "Payout not found")
			return
		}
		if errors.Is(err, ErrInvalidPayoutStatusTransition) {
			httperr.Conflict(w, r, err.Error())
			return
		}
		httperr.InternalServerError(w, r)
		return
	}

	writeJSON(w, http.StatusOK, toPayoutBatchResponse(payout))
}

type disbursePayoutRequest struct {
	ExternalDisbursementID string `json:"external_disbursement_id,omitempty"`
}

func (h *Handler) handleDisbursePayout(w http.ResponseWriter, r *http.Request) {
	idStr := chi.URLParam(r, "id")
	payoutID, err := uuid.Parse(idStr)
	if err != nil {
		httperr.BadRequest(w, r, "Invalid payout UUID", nil)
		return
	}

	var req disbursePayoutRequest
	_ = json.NewDecoder(r.Body).Decode(&req)

	payout, err := h.service.DisbursePayout(r.Context(), payoutID, req.ExternalDisbursementID)
	if err != nil {
		if errors.Is(err, ErrPayoutNotFound) {
			httperr.NotFound(w, r, "Payout not found")
			return
		}
		if errors.Is(err, ErrPayoutNotApproved) {
			httperr.Conflict(w, r, err.Error())
			return
		}
		httperr.InternalServerError(w, r)
		return
	}

	writeJSON(w, http.StatusOK, toPayoutBatchResponse(payout))
}

func writeJSON(w http.ResponseWriter, status int, data any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(data)
}


type createCommunityGroupRequest struct {
	ZoneID       uuid.UUID                `json:"zone_id"`
	Name         string                   `json:"name"`
	GroupType    store.CommunityGroupType `json:"group_type"`
	ContactPhone string                   `json:"contact_phone"`
}

func (h *Handler) handleCreateCommunityGroup(w http.ResponseWriter, r *http.Request) {
	var req createCommunityGroupRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httperr.BadRequest(w, r, "Invalid request body", nil)
		return
	}
	if req.ZoneID == uuid.Nil || strings.TrimSpace(req.Name) == "" || strings.TrimSpace(req.ContactPhone) == "" || req.GroupType == "" {
		httperr.BadRequest(w, r, "zone_id, name, group_type, and contact_phone are required", nil)
		return
	}

	grp, err := h.service.CreateCommunityGroup(r.Context(), CreateCommunityGroupInput{
		ZoneID:       req.ZoneID,
		Name:         strings.TrimSpace(req.Name),
		GroupType:    req.GroupType,
		ContactPhone: strings.TrimSpace(req.ContactPhone),
	})
	if err != nil {
		httperr.InternalServerError(w, r)
		return
	}
	writeJSON(w, http.StatusCreated, grp)
}

func (h *Handler) handleListCommunityGroups(w http.ResponseWriter, r *http.Request) {
	var zoneID *uuid.UUID
	if raw := strings.TrimSpace(r.URL.Query().Get("zone_id")); raw != "" {
		parsed, err := uuid.Parse(raw)
		if err != nil {
			httperr.BadRequest(w, r, "Invalid zone_id UUID", nil)
			return
		}
		zoneID = &parsed
	}

	items, err := h.service.ListCommunityGroups(r.Context(), zoneID)
	if err != nil {
		httperr.InternalServerError(w, r)
		return
	}
	if items == nil {
		items = []store.CommunityGroups{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}


type recordSurveyRequest struct {
	ProjectID            *uuid.UUID      `json:"project_id,omitempty"`
	SpiderFrameID        *uuid.UUID      `json:"spider_frame_id,omitempty"`
	SurveyedByOperatorID *uuid.UUID      `json:"surveyed_by_operator_id,omitempty"`
	SurveyType           string          `json:"survey_type"`
	IndicatorName        string          `json:"indicator_name"`
	MeasuredValue        decimal.Decimal `json:"measured_value"`
	Unit                 string          `json:"unit"`
	RawDataURL           string          `json:"raw_data_url,omitempty"`
	SurveyDate           string          `json:"survey_date,omitempty"`
}

func (h *Handler) handleRecordSurvey(w http.ResponseWriter, r *http.Request) {
	var req recordSurveyRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httperr.BadRequest(w, r, "Invalid request body", nil)
		return
	}
	if strings.TrimSpace(req.SurveyType) == "" || strings.TrimSpace(req.IndicatorName) == "" || strings.TrimSpace(req.Unit) == "" {
		httperr.BadRequest(w, r, "survey_type, indicator_name, and unit are required", nil)
		return
	}

	surveyDate := time.Now().UTC()
	if s := strings.TrimSpace(req.SurveyDate); s != "" {
		parsed, err := time.Parse("2006-01-02", s)
		if err != nil {
			httperr.BadRequest(w, r, "Invalid survey_date format (YYYY-MM-DD)", nil)
			return
		}
		surveyDate = parsed
	}

	var adminIDPtr *uuid.UUID
	if adminID, ok := identity.GetAdminIDFromContext(r.Context()); ok {
		adminIDPtr = &adminID
	}

	rec, err := h.service.RecordSurvey(r.Context(), RecordSurveyInput{
		ProjectID:            req.ProjectID,
		SpiderFrameID:        req.SpiderFrameID,
		SurveyedByOperatorID: req.SurveyedByOperatorID,
		EnteredByAdminID:     adminIDPtr,
		SurveyType:           strings.TrimSpace(req.SurveyType),
		IndicatorName:        strings.TrimSpace(req.IndicatorName),
		MeasuredValue:        req.MeasuredValue,
		Unit:                 strings.TrimSpace(req.Unit),
		RawDataURL:           strings.TrimSpace(req.RawDataURL),
		SurveyDate:           surveyDate,
	})
	if err != nil {
		httperr.InternalServerError(w, r)
		return
	}
	writeJSON(w, http.StatusCreated, rec)
}

func (h *Handler) handleListSurveys(w http.ResponseWriter, r *http.Request) {
	var projectID *uuid.UUID
	if raw := strings.TrimSpace(r.URL.Query().Get("project_id")); raw != "" {
		parsed, err := uuid.Parse(raw)
		if err != nil {
			httperr.BadRequest(w, r, "Invalid project_id UUID", nil)
			return
		}
		projectID = &parsed
	}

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

	items, err := h.service.ListSurveys(r.Context(), projectID, limit, offset)
	if err != nil {
		httperr.InternalServerError(w, r)
		return
	}
	if items == nil {
		items = []store.SurveyRecords{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}
