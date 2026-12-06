package conservation

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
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

// Handler serves HTTP endpoints for conservation projects and adopted fragments.
type Handler struct {
	service *Service
}

// NewHandler constructs a new conservation HTTP handler.
func NewHandler(svc *Service) *Handler {
	return &Handler{service: svc}
}

// RegisterRoutes registers conservation routes on the router.
func (h *Handler) RegisterRoutes(r chi.Router, authMiddleware, adminMiddleware func(http.Handler) http.Handler) {
	r.Route("/v1/app/conservation", func(cr chi.Router) {
		cr.Get("/projects", h.handleListProjects)
		cr.Get("/projects/{id}", h.handleGetProject)

		cr.Group(func(protected chi.Router) {
			protected.Use(authMiddleware)
			protected.Get("/corals/my", h.handleListMyCorals)
			protected.Get("/corals/{id}", h.handleGetCoral)
			protected.Get("/corals/{id}/timeline", h.handleGetCoralTimeline)
			protected.Get("/units/my", h.handleListMyUnits)
		})
	})

	r.Get("/v1/app/impact/summary", h.handleGetImpactSummary)
	r.Get("/v1/app/news", h.handleListNews)

	r.Group(func(adminRouter chi.Router) {
		adminRouter.Use(adminMiddleware)

		// Every back-office role may read the full project list (finance and
		// support need it for reports and donor questions); only operations
		// may change projects.
		adminRouter.Group(func(read chi.Router) {
			read.Use(identity.RequireAdminRole("super_admin", "operations", "finance", "support", "content"))
			read.Get("/v1/admin/conservation/projects", h.handleAdminListProjects)
		})

		adminRouter.Group(func(ops chi.Router) {
			ops.Use(identity.RequireAdminRole("super_admin", "operations"))
			ops.Post("/v1/admin/conservation/zones", h.handleAdminCreateZone)
			ops.Get("/v1/admin/conservation/zones", h.handleAdminListZones)
			ops.Put("/v1/admin/conservation/zones/{id}", h.handleAdminUpdateZone)
			ops.Post("/v1/admin/conservation/projects", h.handleAdminCreateProject)
			ops.Put("/v1/admin/conservation/projects/{id}", h.handleAdminUpdateProject)
			ops.Get("/v1/admin/conservation/projects/{id}/fragments", h.handleAdminListProjectUnits)
			ops.Post("/v1/admin/conservation/frames", h.handleAdminCreateFrame)
			ops.Get("/v1/admin/conservation/frames", h.handleAdminListFrames)
			ops.Post("/v1/admin/conservation/incidents", h.handleAdminReportIncident)
			ops.Get("/v1/admin/conservation/incidents", h.handleAdminListIncidents)
			ops.Patch("/v1/admin/conservation/incidents/{id}/resolve", h.handleAdminResolveIncident)
			ops.Patch("/v1/admin/conservation/fragments/{id}/status", h.handleAdminUpdateFragmentLifecycle)
		})

		adminRouter.Group(func(content chi.Router) {
			content.Use(identity.RequireAdminRole("super_admin", "content", "operations"))
			content.Post("/v1/admin/content/news", h.handleAdminCreateNews)
			content.Put("/v1/admin/content/news/{id}", h.handleAdminUpdateNews)
			content.Delete("/v1/admin/content/news/{id}", h.handleAdminDeleteNews)
		})
	})
}

type projectResponse struct {
	ID                    string  `json:"id"`
	Title                 string  `json:"title"`
	Description           string  `json:"description"`
	Objectives            string  `json:"objectives"`
	Category              string  `json:"category"`
	SpeciesOrTypeName     string  `json:"species_or_type_name"`
	Status                string  `json:"status"`
	PhysicalHealthStatus  string  `json:"physical_health_status"`
	LocationName          string  `json:"location_name"`
	Latitude              float64 `json:"latitude"`
	Longitude             float64 `json:"longitude"`
	ContributorsCount     int64   `json:"contributors_count"`
	CurrencyCode          string  `json:"currency_code"`
	PricePerUnitMoney     string  `json:"price_per_unit_money"`
	PricePerUnitPoints    int64   `json:"price_per_unit_points"`
	TargetAmount          string  `json:"target_amount"`
	TargetUnits           int32   `json:"target_units"`
	FundedUnitsCount      int32   `json:"funded_units_count"`
	PlantedUnitsCount     int32   `json:"planted_units_count"`
	SurvivingUnitsCount   int32   `json:"surviving_units_count"`
	DonationStartDate     string  `json:"donation_start_date"`
	DonationEndDate       string  `json:"donation_end_date"`
	EstimatedPlantingDate string  `json:"estimated_planting_date"`
	ImageURL              string  `json:"image_url"`
	IsUrgent              bool    `json:"is_urgent"`
	CreatedAt             string  `json:"created_at"`
}

func (h *Handler) handleListProjects(w http.ResponseWriter, r *http.Request) {
	h.listProjects(w, r, false)
}

// handleAdminListProjects lists projects in every status (draft, closed,
// planting...) so admins can find and edit them.
func (h *Handler) handleAdminListProjects(w http.ResponseWriter, r *http.Request) {
	h.listProjects(w, r, true)
}

func (h *Handler) listProjects(w http.ResponseWriter, r *http.Request, includeAll bool) {
	limitStr := r.URL.Query().Get("limit")
	limit := 20
	if l, err := strconv.Atoi(limitStr); err == nil && l > 0 {
		if l > 50 {
			limit = 50
		} else {
			limit = l
		}
	}

	categoryFilter := r.URL.Query().Get("category")
	statusFilter := r.URL.Query().Get("status")
	cursor := r.URL.Query().Get("cursor")

	projects, err := h.service.ListProjects(r.Context(), includeAll)
	if err != nil {
		httperr.InternalServerError(w, r)
		return
	}

	filtered := make([]store.ListConservationProjectsRow, 0, len(projects))
	for _, p := range projects {
		if categoryFilter != "" && string(p.Category) != categoryFilter {
			continue
		}
		if statusFilter != "" && string(p.Status) != statusFilter {
			continue
		}
		filtered = append(filtered, p)
	}

	startIndex := 0
	if cursor != "" {
		for i, p := range filtered {
			if p.ID.String() == cursor {
				startIndex = i + 1
				break
			}
		}
	}

	items := make([]projectResponse, 0, limit)
	var nextCursor *string
	for i := startIndex; i < len(filtered); i++ {
		if len(items) >= limit {
			c := filtered[i-1].ID.String()
			nextCursor = &c
			break
		}
		p := filtered[i]

		isUrgent := false
		if p.DonationEndDate.Valid {
			daysUntilEnd := time.Until(p.DonationEndDate.Time).Hours() / 24
			if daysUntilEnd <= 30 && daysUntilEnd >= 0 {
				isUrgent = true
			}
		}
		if p.TargetUnits > 0 && float64(p.FundedUnitsCount)/float64(p.TargetUnits) >= 0.8 {
			isUrgent = true
		}

		var donStart, donEnd, plantEst string
		if p.DonationStartDate.Valid {
			donStart = p.DonationStartDate.Time.Format("2006-01-02")
		}
		if p.DonationEndDate.Valid {
			donEnd = p.DonationEndDate.Time.Format("2006-01-02")
		}
		if p.EstimatedPlantingDate.Valid {
			plantEst = p.EstimatedPlantingDate.Time.Format("2006-01-02")
		}

		lat, _ := decimalutil.FromNumeric(p.Latitude).Float64()
		lon, _ := decimalutil.FromNumeric(p.Longitude).Float64()

		items = append(items, projectResponse{
			ID:                    p.ID.String(),
			Title:                 p.Title,
			Description:           p.Description,
			Objectives:            p.Objectives,
			Category:              string(p.Category),
			SpeciesOrTypeName:     p.SpeciesOrTypeName,
			Status:                string(p.Status),
			PhysicalHealthStatus:  string(p.PhysicalHealthStatus),
			LocationName:          p.LocationName,
			Latitude:              lat,
			Longitude:             lon,
			ContributorsCount:     p.ContributorsCount,
			CurrencyCode:          p.CurrencyCode,
			PricePerUnitMoney:     decimalutil.FromNumeric(p.PricePerUnitMoney).StringFixed(2),
			PricePerUnitPoints:    p.PricePerUnitPoints,
			TargetAmount:          decimalutil.FromNumeric(p.TargetAmount).StringFixed(2),
			TargetUnits:           p.TargetUnits,
			FundedUnitsCount:      p.FundedUnitsCount,
			PlantedUnitsCount:     p.PlantedUnitsCount,
			SurvivingUnitsCount:   p.SurvivingUnitsCount,
			DonationStartDate:     donStart,
			DonationEndDate:       donEnd,
			EstimatedPlantingDate: plantEst,
			ImageURL:              p.ImageUrl,
			IsUrgent:              isUrgent,
			CreatedAt:             time.Now().UTC().Format(time.RFC3339),
		})
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(map[string]interface{}{
		"items":       items,
		"next_cursor": nextCursor,
	})
}

func (h *Handler) handleGetProject(w http.ResponseWriter, r *http.Request) {
	idStr := chi.URLParam(r, "id")
	projectID, err := uuid.Parse(idStr)
	if err != nil {
		httperr.BadRequest(w, r, "Invalid project ID UUID format.", nil)
		return
	}

	p, err := h.service.GetProject(r.Context(), projectID)
	if err == nil && p.Status == store.ProjectStatusDraft {
		// Drafts are unpublished: don't leak them to anyone holding the ID.
		err = ErrProjectNotFound
	}
	if err != nil {
		if errors.Is(err, ErrProjectNotFound) {
			httperr.NotFound(w, r, "Conservation project not found.")
			return
		}
		httperr.InternalServerError(w, r)
		return
	}

	isUrgent := false
	if p.DonationEndDate.Valid {
		daysUntilEnd := time.Until(p.DonationEndDate.Time).Hours() / 24
		if daysUntilEnd <= 30 && daysUntilEnd >= 0 {
			isUrgent = true
		}
	}
	if p.TargetUnits > 0 && float64(p.FundedUnitsCount)/float64(p.TargetUnits) >= 0.8 {
		isUrgent = true
	}

	lat, _ := decimalutil.FromNumeric(p.Latitude).Float64()
	lon, _ := decimalutil.FromNumeric(p.Longitude).Float64()

	resp := projectResponse{
		ID:                    p.ID.String(),
		Title:                 p.Title,
		Description:           p.Description,
		Objectives:            p.Objectives,
		Category:              string(p.Category),
		SpeciesOrTypeName:     p.SpeciesOrTypeName,
		Status:                string(p.Status),
		PhysicalHealthStatus:  string(p.PhysicalHealthStatus),
		LocationName:          p.LocationName,
		Latitude:              lat,
		Longitude:             lon,
		ContributorsCount:     p.ContributorsCount,
		CurrencyCode:          p.CurrencyCode,
		PricePerUnitMoney:     decimalutil.FromNumeric(p.PricePerUnitMoney).StringFixed(2),
		PricePerUnitPoints:    p.PricePerUnitPoints,
		TargetAmount:          decimalutil.FromNumeric(p.TargetAmount).StringFixed(2),
		TargetUnits:           p.TargetUnits,
		FundedUnitsCount:      p.FundedUnitsCount,
		PlantedUnitsCount:     p.PlantedUnitsCount,
		SurvivingUnitsCount:   p.SurvivingUnitsCount,
		DonationStartDate:     p.DonationStartDate.Time.Format("2006-01-02"),
		DonationEndDate:       p.DonationEndDate.Time.Format("2006-01-02"),
		EstimatedPlantingDate: p.EstimatedPlantingDate.Time.Format("2006-01-02"),
		ImageURL:              p.ImageUrl,
		IsUrgent:              isUrgent,
		CreatedAt:             time.Now().UTC().Format(time.RFC3339),
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(resp)
}

func (h *Handler) handleListMyCorals(w http.ResponseWriter, r *http.Request) {
	userID, ok := identity.GetUserIDFromContext(r.Context())
	if !ok {
		httperr.Unauthorized(w, r, "Authentication required.")
		return
	}

	limitStr := r.URL.Query().Get("limit")
	limit := 10
	if l, err := strconv.Atoi(limitStr); err == nil && l > 0 {
		if l > 50 {
			limit = 50
		} else {
			limit = l
		}
	}
	_ = limit

	corals, err := h.service.ListUserAdoptedCorals(r.Context(), userID)
	if err != nil {
		httperr.InternalServerError(w, r)
		return
	}

	type coralItem struct {
		ID              string  `json:"id"`
		FragmentCode    string  `json:"fragment_code"`
		Nickname        *string `json:"nickname"`
		ProjectID       string  `json:"project_id"`
		ProjectName     string  `json:"project_name"`
		SpeciesName     string  `json:"species_name"`
		LifecycleStatus string  `json:"lifecycle_status"`
		HealthStatus    string  `json:"health_status"`
		SpiderFrameTag  *string `json:"spider_frame_tag"`
		LatestPhotoURL  *string `json:"latest_photo_url"`
		PlantedAt       *string `json:"planted_at"`
		CreatedAt       string  `json:"created_at"`
	}

	items := make([]coralItem, 0, len(corals))
	for _, c := range corals {
		var nick *string
		if c.Nickname.Valid {
			nick = &c.Nickname.String
		}
		var photo *string
		if c.LatestPhotoUrl.Valid {
			photo = &c.LatestPhotoUrl.String
		}
		var planted *string
		if c.PlantedAt.Valid {
			p := c.PlantedAt.Time.Format(time.RFC3339)
			planted = &p
		}
		health := "healthy"
		if c.HealthStatus.Valid {
			health = string(c.HealthStatus.EnvironmentalHealthStatus)
		}

		items = append(items, coralItem{
			ID:              c.ID.String(),
			FragmentCode:    c.FragmentCode,
			Nickname:        nick,
			ProjectID:       c.ProjectID.String(),
			ProjectName:     c.ProjectTitle,
			SpeciesName:     c.SpeciesName,
			LifecycleStatus: string(c.LifecycleStatus),
			HealthStatus:    health,
			SpiderFrameTag:  nil,
			LatestPhotoURL:  photo,
			PlantedAt:       planted,
			CreatedAt:       c.CreatedAt.Time.Format(time.RFC3339),
		})
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(map[string]interface{}{
		"items":       items,
		"next_cursor": nil,
	})
}

type unitMilestoneItem struct {
	MilestoneMonth    int32   `json:"milestone_month"`
	MilestoneTitle    string  `json:"milestone_title"`
	MediaURL          string  `json:"media_url"`
	IsVerifiedHealthy bool    `json:"is_verified_healthy"`
	HealthStatus      string  `json:"health_status"`
	SubtitleMetrics   *string `json:"subtitle_metrics"`
	CapturedAt        string  `json:"captured_at"`
}

type conservationUnitItem struct {
	ID              string              `json:"id"`
	UnitCode        string              `json:"unit_code"`
	Nickname        *string             `json:"nickname"`
	Category        string              `json:"category"`
	ProjectID       string              `json:"project_id"`
	ProjectName     string              `json:"project_name"`
	SpeciesName     string              `json:"species_name"`
	LocationName    string              `json:"location_name"`
	Quantity        int32               `json:"quantity"`
	LifecycleStatus string              `json:"lifecycle_status"`
	HealthStatus    string              `json:"health_status"`
	SpiderFrameTag  *string             `json:"spider_frame_tag"`
	LatestPhotoURL  *string             `json:"latest_photo_url"`
	PlantedAt       *string             `json:"planted_at"`
	CreatedAt       string              `json:"created_at"`
	Milestones      []unitMilestoneItem `json:"milestones"`
}

func (h *Handler) handleListMyUnits(w http.ResponseWriter, r *http.Request) {
	userID, ok := identity.GetUserIDFromContext(r.Context())
	if !ok {
		httperr.Unauthorized(w, r, "Authentication required.")
		return
	}

	corals, err := h.service.ListUserAdoptedCorals(r.Context(), userID)
	if err != nil {
		httperr.InternalServerError(w, r)
		return
	}

	donationUnits, err := h.service.ListUserAdoptedDonationUnits(r.Context(), userID)
	if err != nil {
		httperr.InternalServerError(w, r)
		return
	}

	units := make([]conservationUnitItem, 0, len(corals)+len(donationUnits))

	// 1. Process Coral Units
	for _, c := range corals {
		var nick *string
		if c.Nickname.Valid {
			nick = &c.Nickname.String
		}
		var photo *string
		if c.LatestPhotoUrl.Valid {
			photo = &c.LatestPhotoUrl.String
		}
		var planted *string
		if c.PlantedAt.Valid {
			p := c.PlantedAt.Time.Format(time.RFC3339)
			planted = &p
		}
		health := "healthy"
		if c.HealthStatus.Valid {
			health = string(c.HealthStatus.EnvironmentalHealthStatus)
		}

		dbMilestones, err := h.service.ListCoralMilestones(r.Context(), c.ID)
		if err != nil {
			httperr.InternalServerError(w, r)
			return
		}
		recorded := make([]recordedMilestone, 0, len(dbMilestones))
		for _, m := range dbMilestones {
			if !m.MilestoneMonth.Valid {
				continue
			}
			var sub *string
			if m.SubtitleMetrics.Valid {
				sub = &m.SubtitleMetrics.String
			}
			hStatus := health
			if m.HealthStatus.Valid {
				hStatus = string(m.HealthStatus.EnvironmentalHealthStatus)
			}
			recorded = append(recorded, recordedMilestone{
				Month:             m.MilestoneMonth.Int32,
				Title:             m.MilestoneTitle.String,
				MediaURL:          m.MediaUrl,
				IsVerifiedHealthy: m.IsVerifiedHealthy,
				HealthStatus:      hStatus,
				Subtitle:          sub,
				CapturedAt:        m.CapturedAt.Time,
			})
		}
		defaultPhoto := "https://images.unsplash.com/photo-1546026423-cc4642628d2b"
		if photo != nil {
			defaultPhoto = *photo
		}
		plantedTime := c.CreatedAt.Time
		if c.PlantedAt.Valid {
			plantedTime = c.PlantedAt.Time
		}
		milestones := buildUnitMilestones(coralMilestoneTemplates, recorded, plantedTime, defaultPhoto)

		units = append(units, conservationUnitItem{
			ID:              c.ID.String(),
			UnitCode:        c.FragmentCode,
			Nickname:        nick,
			Category:        "coral",
			ProjectID:       c.ProjectID.String(),
			ProjectName:     c.ProjectTitle,
			SpeciesName:     c.SpeciesName,
			LocationName:    c.ZoneName,
			Quantity:        1,
			LifecycleStatus: string(c.LifecycleStatus),
			HealthStatus:    health,
			SpiderFrameTag:  nil,
			LatestPhotoURL:  photo,
			PlantedAt:       planted,
			CreatedAt:       c.CreatedAt.Time.Format(time.RFC3339),
			Milestones:      milestones,
		})
	}

	// 2. Process Non-Coral Units (Mangroves, Trees, etc.)
	for _, du := range donationUnits {
		photo := du.ProjectImageUrl
		paidTime := du.CreatedAt.Time
		var plantedStr *string
		if du.PaidAt.Valid {
			paidTime = du.PaidAt.Time
			s := paidTime.Format(time.RFC3339)
			plantedStr = &s
		}

		unitCode := donationUnitCode(du.ProjectCategory, du.ID)

		dbMilestones, err := h.service.ListDonationUnitMilestones(r.Context(), du.ID)
		if err != nil {
			httperr.InternalServerError(w, r)
			return
		}
		recorded := make([]recordedMilestone, 0, len(dbMilestones))
		for _, m := range dbMilestones {
			if !m.MilestoneMonth.Valid {
				continue
			}
			var sub *string
			if m.SubtitleMetrics.Valid {
				sub = &m.SubtitleMetrics.String
			}
			hStatus := "healthy"
			if !m.IsVerifiedHealthy {
				hStatus = "stressed"
			}
			recorded = append(recorded, recordedMilestone{
				Month:             m.MilestoneMonth.Int32,
				Title:             m.MilestoneTitle.String,
				MediaURL:          m.MediaUrl,
				IsVerifiedHealthy: m.IsVerifiedHealthy,
				HealthStatus:      hStatus,
				Subtitle:          sub,
				CapturedAt:        m.CapturedAt.Time,
			})
			// The latest milestone photo replaces the project stock image on the card.
			photo = m.MediaUrl
		}
		templates := treeMilestoneTemplates
		if du.ProjectCategory == string(store.ProjectCategoryMangrove) {
			templates = mangroveMilestoneTemplates
		}
		milestones := buildUnitMilestones(templates, recorded, paidTime, du.ProjectImageUrl)

		units = append(units, conservationUnitItem{
			ID:              du.ID.String(),
			UnitCode:        unitCode,
			Nickname:        nil,
			Category:        du.ProjectCategory,
			ProjectID:       du.ProjectID.String(),
			ProjectName:     du.ProjectTitle,
			SpeciesName:     du.SpeciesName,
			LocationName:    du.LocationName,
			Quantity:        du.UnitQuantity,
			LifecycleStatus: "planted",
			HealthStatus:    "healthy",
			SpiderFrameTag:  nil,
			LatestPhotoURL:  &photo,
			PlantedAt:       plantedStr,
			CreatedAt:       du.CreatedAt.Time.Format(time.RFC3339),
			Milestones:      milestones,
		})
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(map[string]interface{}{
		"items": units,
	})
}

func (h *Handler) handleGetCoral(w http.ResponseWriter, r *http.Request) {
	userID, ok := identity.GetUserIDFromContext(r.Context())
	if !ok {
		httperr.Unauthorized(w, r, "Authentication required.")
		return
	}

	idStr := chi.URLParam(r, "id")
	fragID, err := uuid.Parse(idStr)
	if err != nil {
		httperr.BadRequest(w, r, "Invalid coral fragment UUID format.", nil)
		return
	}

	frag, err := h.service.GetCoralFragment(r.Context(), fragID)
	if err != nil {
		httperr.NotFound(w, r, "Adopted coral fragment not found.")
		return
	}

	if !frag.AdoptedByUserID.Valid || frag.AdoptedByUserID.Bytes != userID {
		httperr.NotFound(w, r, "Adopted coral fragment not found.")
		return
	}

	var nick *string
	if frag.Nickname.Valid {
		nick = &frag.Nickname.String
	}
	var photo *string
	if frag.LatestPhotoUrl.Valid {
		photo = &frag.LatestPhotoUrl.String
	}
	var planted *string
	if frag.PlantedAt.Valid {
		p := frag.PlantedAt.Time.Format(time.RFC3339)
		planted = &p
	}
	var frameTag *string
	if frag.SpiderFrameTag.Valid {
		frameTag = &frag.SpiderFrameTag.String
	}
	health := "healthy"
	if frag.HealthStatus.Valid {
		health = string(frag.HealthStatus.EnvironmentalHealthStatus)
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(map[string]interface{}{
		"id":               frag.ID.String(),
		"fragment_code":    frag.FragmentCode,
		"nickname":         nick,
		"project_id":       frag.ProjectID.String(),
		"project_name":     frag.ProjectTitle,
		"species_name":     frag.SpeciesName,
		"lifecycle_status": string(frag.LifecycleStatus),
		"health_status":    health,
		"spider_frame_tag": frameTag,
		"latest_photo_url": photo,
		"planted_at":       planted,
		"created_at":       frag.CreatedAt.Time.Format(time.RFC3339),
	})
}

func (h *Handler) handleGetCoralTimeline(w http.ResponseWriter, r *http.Request) {
	userID, ok := identity.GetUserIDFromContext(r.Context())
	if !ok {
		httperr.Unauthorized(w, r, "Authentication required.")
		return
	}

	idStr := chi.URLParam(r, "id")
	fragID, err := uuid.Parse(idStr)
	if err != nil {
		httperr.BadRequest(w, r, "Invalid coral fragment UUID format.", nil)
		return
	}

	frag, err := h.service.GetCoralFragment(r.Context(), fragID)
	if err != nil {
		httperr.NotFound(w, r, "Adopted coral fragment not found.")
		return
	}

	if !frag.AdoptedByUserID.Valid || frag.AdoptedByUserID.Bytes != userID {
		httperr.NotFound(w, r, "Adopted coral fragment not found.")
		return
	}

	milestones, err := h.service.ListCoralMilestones(r.Context(), fragID)
	if err != nil {
		httperr.InternalServerError(w, r)
		return
	}

	type milestoneItem struct {
		MilestoneMonth int32   `json:"milestone_month"`
		PhotoURL       string  `json:"photo_url"`
		HealthStatus   string  `json:"health_status"`
		GrowthCM       float64 `json:"growth_cm"`
		Notes          *string `json:"notes"`
		VerifiedAt     string  `json:"verified_at"`
	}

	items := make([]milestoneItem, 0, len(milestones))
	for _, m := range milestones {
		var notes *string
		if m.SubtitleMetrics.Valid {
			notes = &m.SubtitleMetrics.String
		}
		health := "healthy"
		if m.HealthStatus.Valid {
			health = string(m.HealthStatus.EnvironmentalHealthStatus)
		}

		growth := float64(m.MilestoneMonth.Int32) * 0.75
		if m.SubtitleMetrics.Valid {
			var parsed float64
			if n, _ := fmt.Sscanf(m.SubtitleMetrics.String, "%f", &parsed); n > 0 {
				growth = parsed
			}
		}

		items = append(items, milestoneItem{
			MilestoneMonth: m.MilestoneMonth.Int32,
			PhotoURL:       m.MediaUrl,
			HealthStatus:   health,
			GrowthCM:       growth,
			Notes:          notes,
			VerifiedAt:     m.CapturedAt.Time.Format(time.RFC3339),
		})
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(items)
}

func (h *Handler) handleGetImpactSummary(w http.ResponseWriter, r *http.Request) {
	summary, err := h.service.GetImpactSummary(r.Context())
	if err != nil {
		httperr.InternalServerError(w, r)
		return
	}

	biomass, _ := decimalutil.FromNumeric(summary.TotalBiomassRestoredKg).Float64()

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(map[string]interface{}{
		"total_corals_adopted":      summary.TotalCoralsAdopted,
		"total_trees_planted":       summary.TotalTreesPlanted,
		"active_guardians_count":    summary.ActiveGuardiansCount,
		"total_biomass_restored_kg": biomass,
	})
}

func (h *Handler) handleListNews(w http.ResponseWriter, r *http.Request) {
	limitStr := r.URL.Query().Get("limit")
	limit := 10
	if l, err := strconv.Atoi(limitStr); err == nil && l > 0 {
		if l > 50 {
			limit = 50
		} else {
			limit = l
		}
	}

	articles, err := h.service.ListNewsArticles(r.Context(), int32(limit))
	if err != nil {
		httperr.InternalServerError(w, r)
		return
	}

	type newsItem struct {
		ID           string `json:"id"`
		Title        string `json:"title"`
		Category     string `json:"category"`
		Summary      string `json:"summary"`
		Content      string `json:"content"`
		ThumbnailURL string `json:"thumbnail_url"`
		IsFeatured   bool   `json:"is_featured"`
		PublishedAt  string `json:"published_at"`
	}

	items := make([]newsItem, 0, len(articles))
	for _, a := range articles {
		items = append(items, newsItem{
			ID:           a.ID.String(),
			Title:        a.Title,
			Category:     string(a.Category),
			Summary:      a.Summary,
			Content:      a.Content,
			ThumbnailURL: a.ThumbnailUrl,
			IsFeatured:   a.IsFeatured,
			PublishedAt:  a.PublishedAt.Time.Format(time.RFC3339),
		})
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(map[string]interface{}{
		"items":       items,
		"next_cursor": nil,
	})
}

type createZoneRequest struct {
	Name           string                   `json:"name"`
	Region         string                   `json:"region"`
	Province       string                   `json:"province"`
	EcosystemType  store.EcosystemKind      `json:"ecosystem_type"`
	AllocationType store.ZoneAllocationType `json:"allocation_type"`
	Latitude       decimal.Decimal          `json:"latitude"`
	Longitude      decimal.Decimal          `json:"longitude"`
	MinDepthMeters *decimal.Decimal         `json:"min_depth_meters,omitempty"`
	MaxDepthMeters *decimal.Decimal         `json:"max_depth_meters,omitempty"`
}

func (h *Handler) handleAdminCreateZone(w http.ResponseWriter, r *http.Request) {
	var req createZoneRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httperr.BadRequest(w, r, "Invalid request body", nil)
		return
	}
	if req.Name == "" || req.Region == "" || req.Province == "" {
		httperr.BadRequest(w, r, "name, region, and province are required", nil)
		return
	}
	if req.AllocationType == "" {
		req.AllocationType = store.ZoneAllocationTypeB2cPool
	}
	if req.EcosystemType == "" {
		req.EcosystemType = store.EcosystemKindMarineCoral
	}

	z, err := h.service.CreateZone(r.Context(), req.Name, req.Region, req.Province, req.EcosystemType, req.AllocationType, req.Latitude, req.Longitude, req.MinDepthMeters, req.MaxDepthMeters)
	if err != nil {
		httperr.InternalServerError(w, r)
		return
	}

	writeJSON(w, http.StatusCreated, z)
}

func (h *Handler) handleAdminListZones(w http.ResponseWriter, r *http.Request) {
	zones, err := h.service.ListZones(r.Context())
	if err != nil {
		httperr.InternalServerError(w, r)
		return
	}
	writeJSON(w, http.StatusOK, zones)
}

func (h *Handler) handleAdminUpdateZone(w http.ResponseWriter, r *http.Request) {
	idStr := chi.URLParam(r, "id")
	zID, err := uuid.Parse(idStr)
	if err != nil {
		httperr.BadRequest(w, r, "Invalid zone UUID", nil)
		return
	}

	var req createZoneRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httperr.BadRequest(w, r, "Invalid request body", nil)
		return
	}

	z, err := h.service.UpdateZone(r.Context(), zID, req.Name, req.Region, req.Province, req.EcosystemType, req.AllocationType, req.Latitude, req.Longitude, req.MinDepthMeters, req.MaxDepthMeters)
	if err != nil {
		httperr.InternalServerError(w, r)
		return
	}

	writeJSON(w, http.StatusOK, z)
}

type createProjectRequest struct {
	ZoneID                uuid.UUID             `json:"zone_id"`
	Title                 string                `json:"title"`
	Description           string                `json:"description"`
	Objectives            string                `json:"objectives"`
	Category              store.ProjectCategory `json:"category"`
	SpeciesOrTypeName     string                `json:"species_or_type_name"`
	ImageURL              string                `json:"image_url"`
	UnitName              string                `json:"unit_name"`
	CurrencyCode          string                `json:"currency_code"`
	PricePerUnitMoney     decimal.Decimal       `json:"price_per_unit_money"`
	PricePerUnitPoints    int64                 `json:"price_per_unit_points"`
	TargetUnits           int32                 `json:"target_units"`
	TargetAmount          decimal.Decimal       `json:"target_amount"`
	ReplantReservePct     decimal.Decimal       `json:"replant_reserve_pct"`
	DonationStartDate     string                `json:"donation_start_date"`
	DonationEndDate       string                `json:"donation_end_date"`
	EstimatedPlantingDate string                `json:"estimated_planting_date"`
}

func (h *Handler) handleAdminCreateProject(w http.ResponseWriter, r *http.Request) {
	var req createProjectRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httperr.BadRequest(w, r, "Invalid request body", nil)
		return
	}
	if req.Title == "" || req.ZoneID == uuid.Nil {
		httperr.BadRequest(w, r, "title and zone_id are required", nil)
		return
	}

	startDate, _ := time.Parse("2006-01-02", req.DonationStartDate)
	if startDate.IsZero() {
		startDate = time.Now().UTC()
	}
	endDate, _ := time.Parse("2006-01-02", req.DonationEndDate)
	if endDate.IsZero() {
		endDate = startDate.AddDate(0, 6, 0)
	}
	plantDate, _ := time.Parse("2006-01-02", req.EstimatedPlantingDate)
	if plantDate.IsZero() {
		plantDate = endDate.AddDate(0, 1, 0)
	}

	p, err := h.service.CreateProject(r.Context(), CreateProjectInput{
		ZoneID:                req.ZoneID,
		Title:                 req.Title,
		Description:           req.Description,
		Objectives:            req.Objectives,
		Category:              req.Category,
		SpeciesOrTypeName:     req.SpeciesOrTypeName,
		ImageURL:              req.ImageURL,
		UnitName:              req.UnitName,
		CurrencyCode:          req.CurrencyCode,
		PricePerUnitMoney:     req.PricePerUnitMoney,
		PricePerUnitPoints:    req.PricePerUnitPoints,
		TargetUnits:           req.TargetUnits,
		TargetAmount:          req.TargetAmount,
		ReplantReservePct:     req.ReplantReservePct,
		DonationStartDate:     startDate,
		DonationEndDate:       endDate,
		EstimatedPlantingDate: plantDate,
	})
	if err != nil {
		httperr.InternalServerError(w, r)
		return
	}

	writeJSON(w, http.StatusCreated, p)
}

type updateProjectRequest struct {
	Title                string                          `json:"title"`
	Description          string                          `json:"description"`
	Objectives           string                          `json:"objectives"`
	Status               store.ProjectStatus             `json:"status"`
	PhysicalHealthStatus store.EnvironmentalHealthStatus `json:"physical_health_status"`
	PricePerUnitMoney    decimal.Decimal                 `json:"price_per_unit_money"`
	PricePerUnitPoints   int64                           `json:"price_per_unit_points"`
	// ImageURL replaces the cover image when set; omit or "" to keep it.
	ImageURL string `json:"image_url,omitempty"`
}

func (h *Handler) handleAdminUpdateProject(w http.ResponseWriter, r *http.Request) {
	idStr := chi.URLParam(r, "id")
	pID, err := uuid.Parse(idStr)
	if err != nil {
		httperr.BadRequest(w, r, "Invalid project UUID", nil)
		return
	}

	var req updateProjectRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httperr.BadRequest(w, r, "Invalid request body", nil)
		return
	}

	req.ImageURL = strings.TrimSpace(req.ImageURL)
	if req.ImageURL != "" {
		if u, err := url.Parse(req.ImageURL); err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
			httperr.UnprocessableEntity(w, r, "image_url must be an http(s) URL", map[string]string{"image_url": "must be an http(s) URL"})
			return
		}
	}

	p, err := h.service.UpdateProject(r.Context(), pID, req.Title, req.Description, req.Objectives, req.Status, req.PhysicalHealthStatus, req.PricePerUnitMoney, req.PricePerUnitPoints, req.ImageURL)
	if errors.Is(err, ErrProjectNotFound) {
		httperr.NotFound(w, r, "Conservation project not found.")
		return
	}
	if err != nil {
		httperr.InternalServerError(w, r)
		return
	}

	writeJSON(w, http.StatusOK, p)
}

type createFrameRequest struct {
	FrameCode   string          `json:"frame_code"`
	ZoneID      uuid.UUID       `json:"zone_id"`
	CompanyID   *uuid.UUID      `json:"company_id,omitempty"`
	DepthMeters decimal.Decimal `json:"depth_meters"`
	Latitude    decimal.Decimal `json:"latitude"`
	Longitude   decimal.Decimal `json:"longitude"`
	MaxCapacity int32           `json:"max_capacity"`
}

func (h *Handler) handleAdminCreateFrame(w http.ResponseWriter, r *http.Request) {
	var req createFrameRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httperr.BadRequest(w, r, "Invalid request body", nil)
		return
	}
	if req.FrameCode == "" || req.ZoneID == uuid.Nil {
		httperr.BadRequest(w, r, "frame_code and zone_id are required", nil)
		return
	}

	sf, err := h.service.CreateSpiderFrame(r.Context(), req.FrameCode, req.ZoneID, req.CompanyID, req.DepthMeters, req.Latitude, req.Longitude, req.MaxCapacity)
	if err != nil {
		httperr.InternalServerError(w, r)
		return
	}

	writeJSON(w, http.StatusCreated, sf)
}

func (h *Handler) handleAdminListFrames(w http.ResponseWriter, r *http.Request) {
	zoneIDStr := r.URL.Query().Get("zone_id")
	zoneID, err := uuid.Parse(zoneIDStr)
	if err != nil {
		httperr.BadRequest(w, r, "Valid zone_id query param required", nil)
		return
	}

	frames, err := h.service.ListSpiderFrames(r.Context(), zoneID)
	if err != nil {
		httperr.InternalServerError(w, r)
		return
	}

	writeJSON(w, http.StatusOK, frames)
}

type createNewsRequest struct {
	Title        string                `json:"title"`
	Category     store.ProjectCategory `json:"category"`
	Summary      string                `json:"summary"`
	Content      string                `json:"content"`
	ThumbnailURL string                `json:"thumbnail_url"`
	IsFeatured   bool                  `json:"is_featured"`
}

func (h *Handler) handleAdminCreateNews(w http.ResponseWriter, r *http.Request) {
	var req createNewsRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httperr.BadRequest(w, r, "Invalid request body", nil)
		return
	}
	if req.Title == "" || req.Summary == "" {
		httperr.BadRequest(w, r, "title and summary are required", nil)
		return
	}
	if req.Category == "" {
		req.Category = store.ProjectCategoryCoral
	}

	n, err := h.service.CreateNews(r.Context(), req.Title, req.Category, req.Summary, req.Content, req.ThumbnailURL, req.IsFeatured)
	if err != nil {
		httperr.InternalServerError(w, r)
		return
	}

	writeJSON(w, http.StatusCreated, n)
}

func (h *Handler) handleAdminUpdateNews(w http.ResponseWriter, r *http.Request) {
	idStr := chi.URLParam(r, "id")
	nID, err := uuid.Parse(idStr)
	if err != nil {
		httperr.BadRequest(w, r, "Invalid news UUID", nil)
		return
	}

	var req createNewsRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httperr.BadRequest(w, r, "Invalid request body", nil)
		return
	}

	n, err := h.service.UpdateNews(r.Context(), nID, req.Title, req.Category, req.Summary, req.Content, req.ThumbnailURL, req.IsFeatured)
	if err != nil {
		httperr.InternalServerError(w, r)
		return
	}

	writeJSON(w, http.StatusOK, n)
}

func (h *Handler) handleAdminDeleteNews(w http.ResponseWriter, r *http.Request) {
	idStr := chi.URLParam(r, "id")
	nID, err := uuid.Parse(idStr)
	if err != nil {
		httperr.BadRequest(w, r, "Invalid news UUID", nil)
		return
	}

	if err := h.service.DeleteNews(r.Context(), nID); err != nil {
		httperr.InternalServerError(w, r)
		return
	}

	writeJSON(w, http.StatusOK, map[string]string{"message": "News article deleted"})
}

func writeJSON(w http.ResponseWriter, status int, data any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(data)
}

// adminProjectUnitItem is one adopted unit of a project, as listed for the
// admin console when attaching a milestone photo.
type adminProjectUnitItem struct {
	ID string `json:"id"`
	// Kind is "coral_fragment" (send coral_fragment_id to fieldops/media) or
	// "donation" (mangrove/tree unit: send donation_id).
	Kind                     string  `json:"kind"`
	Label                    string  `json:"label"`
	UnitCode                 string  `json:"unit_code"`
	Nickname                 *string `json:"nickname"`
	Category                 string  `json:"category"`
	Ecosystem                string  `json:"ecosystem"`
	Status                   string  `json:"status"`
	Quantity                 int32   `json:"quantity"`
	PlantedAt                *string `json:"planted_at"`
	CreatedAt                string  `json:"created_at"`
	OwnerDisplayName         *string `json:"owner_display_name"`
	OwnerEmailMasked         *string `json:"owner_email_masked"`
	MilestoneMonthsWithMedia []int32 `json:"milestone_months_with_media"`
}

// handleAdminListProjectUnits lists a project's adopted units (coral
// fragments, or paid mangrove/tree donations) so an admin can pick which unit
// a field photo belongs to. Paged with limit (default 50, max 200) and offset.
func (h *Handler) handleAdminListProjectUnits(w http.ResponseWriter, r *http.Request) {
	projectID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httperr.BadRequest(w, r, "Invalid project UUID", nil)
		return
	}

	limit := int32(50)
	if l, err := strconv.Atoi(r.URL.Query().Get("limit")); err == nil && l > 0 {
		if l > 200 {
			l = 200
		}
		limit = int32(l)
	}
	offset := int32(0)
	if o, err := strconv.Atoi(r.URL.Query().Get("offset")); err == nil && o >= 0 {
		offset = int32(o)
	}

	page, err := h.service.ListProjectUnitsForAdmin(r.Context(), projectID, limit, offset)
	if err != nil {
		if errors.Is(err, ErrProjectNotFound) {
			httperr.NotFound(w, r, "Conservation project not found.")
			return
		}
		httperr.InternalServerError(w, r)
		return
	}

	items := make([]adminProjectUnitItem, 0, len(page.Items))
	for _, u := range page.Items {
		item := adminProjectUnitItem{
			ID:                       u.ID.String(),
			Kind:                     u.UnitKind,
			UnitCode:                 u.UnitCode,
			Category:                 u.Category,
			Ecosystem:                u.Ecosystem,
			Status:                   u.Status,
			Quantity:                 u.Quantity,
			CreatedAt:                u.CreatedAt.Time.UTC().Format(time.RFC3339),
			MilestoneMonthsWithMedia: u.MilestoneMonthsWithMedia,
		}
		if item.MilestoneMonthsWithMedia == nil {
			item.MilestoneMonthsWithMedia = []int32{}
		}
		if u.UnitKind == UnitKindDonation {
			item.UnitCode = donationUnitCode(u.Category, u.ID)
		}
		item.Label = item.UnitCode
		if u.Nickname != "" {
			nick := u.Nickname
			item.Nickname = &nick
			item.Label = fmt.Sprintf("%s (%s)", item.UnitCode, nick)
		}
		if u.UnitKind == UnitKindDonation && u.Quantity > 1 {
			item.Label = fmt.Sprintf("%s x%d", item.Label, u.Quantity)
		}
		if u.PlantedAt.Valid {
			p := u.PlantedAt.Time.UTC().Format(time.RFC3339)
			item.PlantedAt = &p
		}
		if u.OwnerEmail.Valid {
			masked := MaskEmail(u.OwnerEmail.String)
			item.OwnerEmailMasked = &masked
		}
		if u.OwnerFullName.Valid && strings.TrimSpace(u.OwnerFullName.String) != "" {
			name := strings.TrimSpace(u.OwnerFullName.String)
			item.OwnerDisplayName = &name
		} else if item.OwnerEmailMasked != nil {
			item.OwnerDisplayName = item.OwnerEmailMasked
		}
		items = append(items, item)
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"items":  items,
		"total":  page.Total,
		"limit":  limit,
		"offset": offset,
	})
}

type reportIncidentRequest struct {
	ProjectID            uuid.UUID                       `json:"project_id"`
	SpiderFrameID        *uuid.UUID                      `json:"spider_frame_id,omitempty"`
	ReportedByOperatorID *uuid.UUID                      `json:"reported_by_operator_id,omitempty"`
	IncidentStatus       store.EnvironmentalHealthStatus `json:"incident_status"`
	Title                string                          `json:"title"`
	Description          string                          `json:"description"`
	AffectedUnitsCount   int32                           `json:"affected_units_count"`
	OccurredAt           *time.Time                      `json:"occurred_at,omitempty"`
}

func isValidHealthStatus(s store.EnvironmentalHealthStatus) bool {
	switch s {
	case store.EnvironmentalHealthStatusHealthy,
		store.EnvironmentalHealthStatusStressed,
		store.EnvironmentalHealthStatusBleaching,
		store.EnvironmentalHealthStatusDiseased,
		store.EnvironmentalHealthStatusRecovering,
		store.EnvironmentalHealthStatusCritical,
		store.EnvironmentalHealthStatusDead:
		return true
	default:
		return false
	}
}

func (h *Handler) handleAdminReportIncident(w http.ResponseWriter, r *http.Request) {
	var req reportIncidentRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httperr.BadRequest(w, r, "Invalid request body", nil)
		return
	}
	if req.ProjectID == uuid.Nil || req.Title == "" || req.Description == "" || !isValidHealthStatus(req.IncidentStatus) {
		httperr.BadRequest(w, r, "project_id, valid incident_status, title, and description are required", nil)
		return
	}

	var adminIDPtr *uuid.UUID
	if adminID, ok := identity.GetAdminIDFromContext(r.Context()); ok {
		adminIDPtr = &adminID
	}
	occurredAt := time.Now().UTC()
	if req.OccurredAt != nil && !req.OccurredAt.IsZero() {
		occurredAt = *req.OccurredAt
	}

	rec, err := h.service.ReportProjectIncident(r.Context(), ReportProjectIncidentInput{
		ProjectID:            req.ProjectID,
		SpiderFrameID:        req.SpiderFrameID,
		ReportedByAdminID:    adminIDPtr,
		ReportedByOperatorID: req.ReportedByOperatorID,
		IncidentStatus:       req.IncidentStatus,
		Title:                req.Title,
		Description:          req.Description,
		AffectedUnitsCount:   req.AffectedUnitsCount,
		OccurredAt:           occurredAt,
	})
	if err != nil {
		httperr.InternalServerError(w, r)
		return
	}
	writeJSON(w, http.StatusCreated, rec)
}

func (h *Handler) handleAdminListIncidents(w http.ResponseWriter, r *http.Request) {
	var projectID *uuid.UUID
	if raw := r.URL.Query().Get("project_id"); raw != "" {
		parsed, err := uuid.Parse(raw)
		if err != nil {
			httperr.BadRequest(w, r, "Invalid project_id UUID", nil)
			return
		}
		projectID = &parsed
	}

	limit := int32(50)
	if raw := r.URL.Query().Get("limit"); raw != "" {
		if v, err := strconv.Atoi(raw); err == nil && v > 0 && v <= 200 {
			limit = int32(v)
		}
	}
	offset := int32(0)
	if raw := r.URL.Query().Get("offset"); raw != "" {
		if v, err := strconv.Atoi(raw); err == nil && v >= 0 {
			offset = int32(v)
		}
	}

	items, err := h.service.ListProjectIncidents(r.Context(), projectID, limit, offset)
	if err != nil {
		httperr.InternalServerError(w, r)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (h *Handler) handleAdminResolveIncident(w http.ResponseWriter, r *http.Request) {
	incidentID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httperr.BadRequest(w, r, "Invalid incident UUID", nil)
		return
	}
	rec, err := h.service.ResolveProjectIncident(r.Context(), incidentID)
	if err != nil {
		httperr.NotFound(w, r, "Project incident not found")
		return
	}
	writeJSON(w, http.StatusOK, rec)
}


type updateFragmentLifecycleRequest struct {
	LifecycleStatus     store.FragmentLifecycleStatus    `json:"lifecycle_status"`
	HealthStatus        *store.EnvironmentalHealthStatus `json:"health_status,omitempty"`
	PlantedByOperatorID *uuid.UUID                       `json:"planted_by_operator_id,omitempty"`
	LatestPhotoURL      string                           `json:"latest_photo_url,omitempty"`
}

func isValidFragmentLifecycleStatus(s store.FragmentLifecycleStatus) bool {
	switch s {
	case store.FragmentLifecycleStatusPendingPlanting,
		store.FragmentLifecycleStatusPlanted,
		store.FragmentLifecycleStatusMonitoring,
		store.FragmentLifecycleStatusDeceased,
		store.FragmentLifecycleStatusRelocated:
		return true
	default:
		return false
	}
}

func (h *Handler) handleAdminUpdateFragmentLifecycle(w http.ResponseWriter, r *http.Request) {
	fragID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httperr.BadRequest(w, r, "Invalid fragment UUID", nil)
		return
	}
	var req updateFragmentLifecycleRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httperr.BadRequest(w, r, "Invalid request body", nil)
		return
	}
	if !isValidFragmentLifecycleStatus(req.LifecycleStatus) {
		httperr.BadRequest(w, r, "Invalid lifecycle_status", nil)
		return
	}
	if req.HealthStatus != nil && !isValidHealthStatus(*req.HealthStatus) {
		httperr.BadRequest(w, r, "Invalid health_status", nil)
		return
	}

	rec, err := h.service.UpdateFragmentLifecycle(r.Context(), fragID, UpdateFragmentLifecycleInput{
		LifecycleStatus:     req.LifecycleStatus,
		HealthStatus:        req.HealthStatus,
		PlantedByOperatorID: req.PlantedByOperatorID,
		LatestPhotoURL:      req.LatestPhotoURL,
	})
	if err != nil {
		httperr.NotFound(w, r, "Coral fragment not found")
		return
	}
	writeJSON(w, http.StatusOK, rec)
}
