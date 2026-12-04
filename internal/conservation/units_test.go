package conservation_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Drewron0/bioverse-backend/internal/conservation"
	"github.com/Drewron0/bioverse-backend/internal/fieldops"
	"github.com/Drewron0/bioverse-backend/internal/identity"
	"github.com/Drewron0/bioverse-backend/internal/platform/config"
	"github.com/Drewron0/bioverse-backend/internal/platform/database"
	"github.com/Drewron0/bioverse-backend/internal/platform/store"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/shopspring/decimal"
)

type unitJSON struct {
	ID         string `json:"id"`
	Category   string `json:"category"`
	Milestones []struct {
		MilestoneMonth int32  `json:"milestone_month"`
		MediaURL       string `json:"media_url"`
		HealthStatus   string `json:"health_status"`
	} `json:"milestones"`
}

type adminUnitJSON struct {
	ID                       string  `json:"id"`
	Kind                     string  `json:"kind"`
	Label                    string  `json:"label"`
	Ecosystem                string  `json:"ecosystem"`
	OwnerDisplayName         *string `json:"owner_display_name"`
	OwnerEmailMasked         *string `json:"owner_email_masked"`
	MilestoneMonthsWithMedia []int32 `json:"milestone_months_with_media"`
}

// TestMilestoneMediaReachesUnitTimelines records field photos for a coral
// fragment and for a mangrove/tree donation unit, then checks that both show
// up in the owner's GET /v1/app/conservation/units/my and in the admin unit
// list. Uses the seeded local data; the photos are removed afterwards.
func TestMilestoneMediaReachesUnitTimelines(t *testing.T) {
	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("failed to load config: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	pool, err := database.NewPool(ctx, cfg.Database)
	if err != nil {
		t.Fatalf("failed to connect to db: %v", err)
	}
	defer pool.Close()

	q := store.New(pool)
	svc := conservation.NewService(pool, q)
	fieldSvc := fieldops.NewService(pool, q, cfg.Auth.AppEncryptionKey, cfg.Auth.HMACSecret)

	var fragID, coralProjectID, coralOwnerID uuid.UUID
	var oldPhoto pgtype.Text
	var oldMonitored pgtype.Timestamptz
	err = pool.QueryRow(ctx, `
		SELECT id, project_id, adopted_by_user_id, latest_photo_url, last_monitored_at
		FROM coral_fragments WHERE adopted_by_user_id IS NOT NULL
		ORDER BY created_at LIMIT 1`).Scan(&fragID, &coralProjectID, &coralOwnerID, &oldPhoto, &oldMonitored)
	if err != nil {
		t.Skipf("no adopted coral fragment seeded: %v", err)
	}
	var donationID, plantProjectID, plantOwnerID uuid.UUID
	err = pool.QueryRow(ctx, `
		SELECT d.id, d.project_id, d.user_id FROM donations d
		JOIN conservation_projects cp ON cp.id = d.project_id
		WHERE d.payment_status = 'paid' AND cp.category != 'coral'
		ORDER BY d.created_at LIMIT 1`).Scan(&donationID, &plantProjectID, &plantOwnerID)
	if err != nil {
		t.Skipf("no paid mangrove/tree donation seeded: %v", err)
	}

	var mediaIDs []uuid.UUID
	t.Cleanup(func() {
		bg := context.Background()
		cleanupPool, err := database.NewPool(bg, cfg.Database)
		if err != nil {
			return
		}
		defer cleanupPool.Close()
		_, _ = cleanupPool.Exec(bg, `DELETE FROM media_evidences WHERE id = ANY($1)`, mediaIDs)
		_, _ = cleanupPool.Exec(bg, `UPDATE coral_fragments SET latest_photo_url = $2, last_monitored_at = $3 WHERE id = $1`,
			fragID, oldPhoto, oldMonitored)
	})

	suffix := uuid.NewString()[:8]
	coralURL := "http://127.0.0.1:9000/bioverse-media/field_evidence/test-coral-" + suffix + ".jpg"
	plantURL := "http://127.0.0.1:9000/bioverse-media/field_evidence/test-plant-" + suffix + ".jpg"
	record := func(in fieldops.RecordMediaEvidenceInput) (*store.MediaEvidences, error) {
		in.MilestoneTitle = "Test milestone"
		in.Latitude = decimal.NewFromFloat(-8.1)
		in.Longitude = decimal.NewFromFloat(115.2)
		in.CapturedAt = time.Now().UTC()
		ev, err := fieldSvc.RecordMediaEvidence(ctx, in)
		if ev != nil {
			mediaIDs = append(mediaIDs, ev.ID)
		}
		return ev, err
	}

	// Invalid targets are refused.
	if _, err := record(fieldops.RecordMediaEvidenceInput{ProjectID: coralProjectID, MilestoneMonth: 1, MediaURL: coralURL, CoralFragmentID: &fragID, DonationID: &donationID}); !errors.Is(err, fieldops.ErrMediaUnitConflict) {
		t.Errorf("expected ErrMediaUnitConflict, got %v", err)
	}
	if _, err := record(fieldops.RecordMediaEvidenceInput{ProjectID: plantProjectID, MilestoneMonth: 1, MediaURL: coralURL, CoralFragmentID: &fragID}); !errors.Is(err, fieldops.ErrMediaUnitNotInProject) {
		t.Errorf("expected ErrMediaUnitNotInProject for fragment of another project, got %v", err)
	}
	if _, err := record(fieldops.RecordMediaEvidenceInput{ProjectID: coralProjectID, MilestoneMonth: 1, MediaURL: plantURL, DonationID: &donationID}); !errors.Is(err, fieldops.ErrMediaUnitNotInProject) {
		t.Errorf("expected ErrMediaUnitNotInProject for donation of another project, got %v", err)
	}
	if _, err := record(fieldops.RecordMediaEvidenceInput{ProjectID: uuid.New(), MilestoneMonth: 1, MediaURL: plantURL}); !errors.Is(err, fieldops.ErrMediaProjectNotFound) {
		t.Errorf("expected ErrMediaProjectNotFound, got %v", err)
	}
	if _, err := record(fieldops.RecordMediaEvidenceInput{ProjectID: coralProjectID, MilestoneMonth: 1, CoralFragmentID: &fragID}); !errors.Is(err, fieldops.ErrMediaURLRequired) {
		t.Errorf("expected ErrMediaURLRequired, got %v", err)
	}

	// Valid photos: month 3 for the coral fragment, month 1 for the plant unit.
	if _, err := record(fieldops.RecordMediaEvidenceInput{ProjectID: coralProjectID, MilestoneMonth: 3, MediaURL: coralURL, CoralFragmentID: &fragID}); err != nil {
		t.Fatalf("failed to record coral media: %v", err)
	}
	ev, err := record(fieldops.RecordMediaEvidenceInput{ProjectID: plantProjectID, MilestoneMonth: 1, MediaURL: plantURL, DonationID: &donationID})
	if err != nil {
		t.Fatalf("failed to record donation unit media: %v", err)
	}
	if !ev.DonationID.Valid || uuid.UUID(ev.DonationID.Bytes) != donationID {
		t.Errorf("media should be linked to donation %s, got %v", donationID, ev.DonationID)
	}
	var latest pgtype.Text
	if err := pool.QueryRow(ctx, `SELECT latest_photo_url FROM coral_fragments WHERE id = $1`, fragID).Scan(&latest); err != nil || latest.String != coralURL {
		t.Errorf("coral latest_photo_url should be the new photo, got %v (err %v)", latest, err)
	}

	handler := conservation.NewHandler(svc)
	myUnits := func(userID uuid.UUID) []unitJSON {
		asUser := func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), identity.UserIDContextKey, userID)))
			})
		}
		r := chi.NewRouter()
		handler.RegisterRoutes(r, asUser, asUser)
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/app/conservation/units/my", nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("units/my returned %d: %s", rec.Code, rec.Body.String())
		}
		var body struct {
			Items []unitJSON `json:"items"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("bad units/my body: %v", err)
		}
		return body.Items
	}
	checkTimeline := func(units []unitJSON, unitID uuid.UUID, month int32, url string) {
		t.Helper()
		for _, u := range units {
			if u.ID != unitID.String() {
				continue
			}
			if len(u.Milestones) != 3 {
				t.Fatalf("unit %s: expected 3 milestones, got %d", unitID, len(u.Milestones))
			}
			for _, m := range u.Milestones {
				if m.MilestoneMonth == month {
					if m.MediaURL != url || m.HealthStatus == "scheduled" {
						t.Errorf("unit %s month %d: expected uploaded photo, got %+v", unitID, month, m)
					}
				} else if m.HealthStatus != "scheduled" && m.MediaURL == url {
					t.Errorf("unit %s month %d wrongly shows the month %d photo", unitID, m.MilestoneMonth, month)
				}
			}
			return
		}
		t.Fatalf("unit %s missing from units/my", unitID)
	}
	checkTimeline(myUnits(coralOwnerID), fragID, 3, coralURL)
	checkTimeline(myUnits(plantOwnerID), donationID, 1, plantURL)

	// Admin unit list (handler mounted without the admin auth middleware).
	adminList := func(projectID uuid.UUID, query string) (int, []adminUnitJSON, int64) {
		passthrough := func(next http.Handler) http.Handler { return next }
		ctxAdmin := func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				c := context.WithValue(r.Context(), identity.AdminRoleContextKey, "operations")
				c = context.WithValue(c, identity.AdminIDContextKey, uuid.New())
				next.ServeHTTP(w, r.WithContext(c))
			})
		}
		r := chi.NewRouter()
		handler.RegisterRoutes(r, passthrough, ctxAdmin)
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/admin/conservation/projects/"+projectID.String()+"/fragments"+query, nil))
		var body struct {
			Items []adminUnitJSON `json:"items"`
			Total int64           `json:"total"`
		}
		if rec.Code == http.StatusOK {
			if strings.Contains(rec.Body.String(), "@bioverse") && strings.Contains(rec.Body.String(), "\"owner_email\"") {
				t.Errorf("admin list must not expose full emails: %s", rec.Body.String())
			}
			if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
				t.Fatalf("bad admin list body: %v", err)
			}
		}
		return rec.Code, body.Items, body.Total
	}
	findUnit := func(items []adminUnitJSON, id uuid.UUID) *adminUnitJSON {
		for i := range items {
			if items[i].ID == id.String() {
				return &items[i]
			}
		}
		return nil
	}

	code, items, total := adminList(coralProjectID, "?limit=200")
	if code != http.StatusOK {
		t.Fatalf("admin list returned %d", code)
	}
	frag := findUnit(items, fragID)
	if frag == nil || frag.Kind != conservation.UnitKindCoralFragment || frag.Ecosystem != "marine_coral" {
		t.Fatalf("coral fragment missing or wrong kind/ecosystem: %+v", frag)
	}
	if len(frag.MilestoneMonthsWithMedia) != 1 || frag.MilestoneMonthsWithMedia[0] != 3 {
		t.Errorf("coral fragment months with media = %v, want [3]", frag.MilestoneMonthsWithMedia)
	}
	if frag.OwnerEmailMasked == nil || !strings.Contains(*frag.OwnerEmailMasked, "***") || frag.OwnerDisplayName == nil {
		t.Errorf("owner should be shown by name with a masked email: %+v", frag)
	}
	if total < int64(len(items)) {
		t.Errorf("total %d smaller than page %d", total, len(items))
	}

	_, items, _ = adminList(plantProjectID, "")
	plant := findUnit(items, donationID)
	if plant == nil || plant.Kind != conservation.UnitKindDonation {
		t.Fatalf("donation unit missing or wrong kind: %+v", plant)
	}
	if len(plant.MilestoneMonthsWithMedia) != 1 || plant.MilestoneMonthsWithMedia[0] != 1 {
		t.Errorf("donation unit months with media = %v, want [1]", plant.MilestoneMonthsWithMedia)
	}
	if !strings.HasPrefix(plant.Label, "MNG-") && !strings.HasPrefix(plant.Label, "TRE-") {
		t.Errorf("donation unit label should be MNG-/TRE- code, got %q", plant.Label)
	}

	// Paging past the end still reports the total; unknown project is 404.
	code, items, totalPastEnd := adminList(coralProjectID, "?limit=1&offset=100000")
	if code != http.StatusOK || len(items) != 0 || totalPastEnd != total {
		t.Errorf("past-the-end page: code %d, %d items, total %d (want %d)", code, len(items), totalPastEnd, total)
	}
	if code, _, _ := adminList(uuid.New(), ""); code != http.StatusNotFound {
		t.Errorf("unknown project should be 404, got %d", code)
	}
}
