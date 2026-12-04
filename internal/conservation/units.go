package conservation

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/Drewron0/bioverse-backend/internal/platform/store"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
)

// Unit kinds returned by the admin unit list. They tell the admin console
// which field POST /v1/admin/fieldops/media needs for a milestone photo.
const (
	UnitKindCoralFragment = "coral_fragment" // send coral_fragment_id
	UnitKindDonation      = "donation"       // send donation_id (mangrove / tree)
)

// milestoneMonths are the monitoring checkpoints shown on every unit timeline.
var milestoneMonths = [3]int32{1, 3, 6}

// milestoneTemplate is the "scheduled" placeholder shown until field media
// arrives for that month.
type milestoneTemplate struct {
	Title    string
	Subtitle string
}

var (
	coralMilestoneTemplates = [3]milestoneTemplate{
		{"Bulan 1: Penempelan & Adaptasi Substrat", "Jadwal monitoring bulan ke-1: Target pemantauan adaptasi substrat dan polip karang"},
		{"Bulan 3: Pertumbuhan Cabang & Kalsifikasi", "Jadwal monitoring bulan ke-3: Target pemantauan percabangan dan kalsifikasi struktur"},
		{"Bulan 6: Koloni Mandiri & Ekosistem Mikro", "Jadwal monitoring bulan ke-6: Target pemantauan koloni mandiri dan biota karang"},
	}
	mangroveMilestoneTemplates = [3]milestoneTemplate{
		{"Bulan 1: Penanaman Bibit Mangrove", "Jadwal monitoring bulan ke-1: Target pemantauan bibit mangrove dan ajir pelindung"},
		{"Bulan 3: Perkembangan Akar Tunjang", "Jadwal monitoring bulan ke-3: Target pemantauan perkembangan akar tunjang dan helai daun"},
		{"Bulan 6: Pemantapan Sabuk Hijau Pesisir", "Jadwal monitoring bulan ke-6: Target pemantauan sabuk hijau mangrove pesisir"},
	}
	treeMilestoneTemplates = [3]milestoneTemplate{
		{"Bulan 1: Penanaman Pohon di Lereng", "Jadwal monitoring bulan ke-1: Target pemantauan bibit pohon di lereng"},
		{"Bulan 3: Penguatan Batang & Perakaran", "Jadwal monitoring bulan ke-3: Target pemantauan penguatan batang dan perakaran tanah dalam"},
		{"Bulan 6: Pembentukan Kanopi & Konservasi Air", "Jadwal monitoring bulan ke-6: Target pemantauan pembentukan kanopi dan resapan air"},
	}
)

// recordedMilestone is one field photo already stored in media_evidences.
type recordedMilestone struct {
	Month             int32
	Title             string
	MediaURL          string
	IsVerifiedHealthy bool
	HealthStatus      string
	Subtitle          *string
	CapturedAt        time.Time
}

// buildUnitMilestones returns one entry per milestone month (1, 3, 6): the
// newest recorded photo for that month, or a "scheduled" placeholder dated
// from plantedAt when nothing was uploaded yet.
func buildUnitMilestones(templates [3]milestoneTemplate, recorded []recordedMilestone, plantedAt time.Time, placeholderPhoto string) []unitMilestoneItem {
	latest := make(map[int32]recordedMilestone, len(recorded))
	for _, m := range recorded {
		if prev, ok := latest[m.Month]; !ok || !m.CapturedAt.Before(prev.CapturedAt) {
			latest[m.Month] = m
		}
	}

	items := make([]unitMilestoneItem, 0, len(milestoneMonths))
	for i, month := range milestoneMonths {
		tpl := templates[i]
		if m, ok := latest[month]; ok {
			title := m.Title
			if strings.TrimSpace(title) == "" {
				title = tpl.Title
			}
			items = append(items, unitMilestoneItem{
				MilestoneMonth:    month,
				MilestoneTitle:    title,
				MediaURL:          m.MediaURL,
				IsVerifiedHealthy: m.IsVerifiedHealthy,
				HealthStatus:      m.HealthStatus,
				SubtitleMetrics:   m.Subtitle,
				CapturedAt:        m.CapturedAt.UTC().Format(time.RFC3339),
			})
			continue
		}
		sub := tpl.Subtitle
		items = append(items, unitMilestoneItem{
			MilestoneMonth:    month,
			MilestoneTitle:    tpl.Title,
			MediaURL:          placeholderPhoto,
			IsVerifiedHealthy: false,
			HealthStatus:      "scheduled",
			SubtitleMetrics:   &sub,
			CapturedAt:        plantedAt.AddDate(0, int(month), 0).UTC().Format(time.RFC3339),
		})
	}
	return items
}

// donationUnitCode is the label shown for a mangrove/tree unit (one paid donation).
func donationUnitCode(category string, donationID uuid.UUID) string {
	prefix := "MNG"
	if category == string(store.ProjectCategoryTree) {
		prefix = "TRE"
	}
	return fmt.Sprintf("%s-%s", prefix, donationID.String()[:8])
}

// ListDonationUnitMilestones returns milestone photos linked to a mangrove/tree donation unit.
func (s *Service) ListDonationUnitMilestones(ctx context.Context, donationID uuid.UUID) ([]store.ListDonationUnitMilestonesRow, error) {
	return s.store.ListDonationUnitMilestones(ctx, pgtype.UUID{Bytes: donationID, Valid: true})
}

// ProjectUnitPage is one page of a project's adopted units for the admin console.
type ProjectUnitPage struct {
	Items []store.ListProjectUnitsForAdminRow
	Total int64
}

// ListProjectUnitsForAdmin returns the adopted units of a project (coral
// fragments, or paid mangrove/tree donations) with the milestone months that
// already have media. Returns ErrProjectNotFound for an unknown project.
func (s *Service) ListProjectUnitsForAdmin(ctx context.Context, projectID uuid.UUID, limit, offset int32) (*ProjectUnitPage, error) {
	if _, err := s.GetProject(ctx, projectID); err != nil {
		return nil, err
	}
	rows, err := s.store.ListProjectUnitsForAdmin(ctx, store.ListProjectUnitsForAdminParams{
		ProjectID: projectID,
		RowLimit:  limit,
		RowOffset: offset,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to list project units: %w", err)
	}
	page := &ProjectUnitPage{Items: rows}
	if len(rows) > 0 {
		page.Total = rows[0].TotalCount
	} else if offset > 0 {
		// Past the last page: COUNT(*) OVER () has no row to ride on.
		all, err := s.store.ListProjectUnitsForAdmin(ctx, store.ListProjectUnitsForAdminParams{
			ProjectID: projectID,
			RowLimit:  1,
			RowOffset: 0,
		})
		if err != nil {
			return nil, fmt.Errorf("failed to count project units: %w", err)
		}
		if len(all) > 0 {
			page.Total = all[0].TotalCount
		}
	}
	return page, nil
}

// MaskEmail hides most of an email address: "budi.santoso@gmail.com" becomes
// "b***o@g***.com". Admin unit lists never expose full donor emails.
func MaskEmail(email string) string {
	email = strings.TrimSpace(email)
	at := strings.LastIndex(email, "@")
	if at <= 0 || at == len(email)-1 {
		return "***"
	}
	local, domain := email[:at], email[at+1:]

	maskedLocal := local[:1] + "***"
	if len(local) > 2 {
		maskedLocal += local[len(local)-1:]
	}

	maskedDomain := "***"
	if dot := strings.LastIndex(domain, "."); dot > 0 {
		maskedDomain = domain[:1] + "***" + domain[dot:]
	}
	return maskedLocal + "@" + maskedDomain
}
