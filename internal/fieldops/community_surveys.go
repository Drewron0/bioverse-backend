package fieldops

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/Drewron0/bioverse-backend/internal/identity"
	"github.com/Drewron0/bioverse-backend/internal/platform/decimalutil"
	"github.com/Drewron0/bioverse-backend/internal/platform/httperr"
	"github.com/Drewron0/bioverse-backend/internal/platform/store"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/shopspring/decimal"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// Community groups and biodiversity surveys, from the B2B backend branch.

// CreateCommunityGroupInput defines input for onboarding a local conservation community group.
type CreateCommunityGroupInput struct {
	ZoneID       uuid.UUID
	Name         string
	GroupType    store.CommunityGroupType
	ContactPhone string
}

// CreateCommunityGroup registers a local diver/planter community partner group.
func (s *Service) CreateCommunityGroup(ctx context.Context, in CreateCommunityGroupInput) (*store.CommunityGroups, error) {
	if in.ZoneID == uuid.Nil || in.Name == "" || in.ContactPhone == "" {
		return nil, errors.New("zone_id, name, and contact_phone are required")
	}
	id, _ := uuid.NewV7()
	rec, err := s.store.CreateCommunityGroup(ctx, store.CreateCommunityGroupParams{
		ID:           id,
		ZoneID:       in.ZoneID,
		Name:         in.Name,
		GroupType:    in.GroupType,
		ContactPhone: in.ContactPhone,
		IsActive:     true,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to create community group: %w", err)
	}
	return &rec, nil
}

// ListCommunityGroups lists active community partner groups, optionally filtered by conservation zone.
func (s *Service) ListCommunityGroups(ctx context.Context, zoneID *uuid.UUID) ([]store.CommunityGroups, error) {
	if zoneID != nil && *zoneID != uuid.Nil {
		return s.store.ListCommunityGroupsByZone(ctx, *zoneID)
	}
	return s.store.ListCommunityGroups(ctx)
}

// RecordSurveyInput defines ecological field survey measurements (biodiversity, coral growth, mangrove density).
type RecordSurveyInput struct {
	ProjectID            *uuid.UUID
	SpiderFrameID        *uuid.UUID
	SurveyedByOperatorID *uuid.UUID
	EnteredByAdminID     *uuid.UUID
	SurveyType           string
	IndicatorName        string
	MeasuredValue        decimal.Decimal
	Unit                 string
	RawDataURL           string
	SurveyDate           time.Time
}

// RecordSurvey persists a scientific biodiversity survey record.
func (s *Service) RecordSurvey(ctx context.Context, in RecordSurveyInput) (*store.SurveyRecords, error) {
	if in.SurveyType == "" || in.IndicatorName == "" || in.Unit == "" {
		return nil, errors.New("survey_type, indicator_name, and unit are required")
	}
	id, _ := uuid.NewV7()
	var projID, frameID, opID, adminID pgtype.UUID
	if in.ProjectID != nil {
		projID = pgtype.UUID{Bytes: *in.ProjectID, Valid: true}
	}
	if in.SpiderFrameID != nil {
		frameID = pgtype.UUID{Bytes: *in.SpiderFrameID, Valid: true}
	}
	if in.SurveyedByOperatorID != nil {
		opID = pgtype.UUID{Bytes: *in.SurveyedByOperatorID, Valid: true}
	}
	if in.EnteredByAdminID != nil {
		adminID = pgtype.UUID{Bytes: *in.EnteredByAdminID, Valid: true}
	}
	surveyDate := in.SurveyDate
	if surveyDate.IsZero() {
		surveyDate = time.Now().UTC()
	}

	rec, err := s.store.CreateSurveyRecord(ctx, store.CreateSurveyRecordParams{
		ID:                   id,
		ProjectID:            projID,
		SpiderFrameID:        frameID,
		SurveyedByOperatorID: opID,
		EnteredByAdminID:     adminID,
		SurveyType:           in.SurveyType,
		IndicatorName:        in.IndicatorName,
		MeasuredValue:        decimalutil.ToNumeric(in.MeasuredValue),
		Unit:                 in.Unit,
		RawDataUrl:           pgtype.Text{String: in.RawDataURL, Valid: in.RawDataURL != ""},
		SurveyDate:           pgtype.Date{Time: surveyDate, Valid: true},
	})
	if err != nil {
		return nil, fmt.Errorf("failed to record survey: %w", err)
	}
	return &rec, nil
}

// ListSurveys lists scientific field survey records, optionally filtered by project_id.
func (s *Service) ListSurveys(ctx context.Context, projectID *uuid.UUID, limit, offset int32) ([]store.SurveyRecords, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	if offset < 0 {
		offset = 0
	}
	if projectID != nil && *projectID != uuid.Nil {
		return s.store.ListSurveyRecordsByProject(ctx, store.ListSurveyRecordsByProjectParams{
			ProjectID: pgtype.UUID{Bytes: *projectID, Valid: true},
			Limit:     limit,
			Offset:    offset,
		})
	}
	return s.store.ListSurveyRecords(ctx, store.ListSurveyRecordsParams{
		Limit:  limit,
		Offset: offset,
	})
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
