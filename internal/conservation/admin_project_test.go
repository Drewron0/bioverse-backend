package conservation_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/Drewron0/bioverse-backend/internal/conservation"
	"github.com/Drewron0/bioverse-backend/internal/platform/config"
	"github.com/Drewron0/bioverse-backend/internal/platform/database"
	"github.com/Drewron0/bioverse-backend/internal/platform/decimalutil"
	"github.com/Drewron0/bioverse-backend/internal/platform/store"
)

// Admins can swap a project's cover image, an empty image keeps it, and a
// project moved to draft disappears from the public detail endpoint.
func TestAdminProjectImageAndDraftVisibility(t *testing.T) {
	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("load config: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	t.Cleanup(cancel)
	pool, err := database.NewPool(ctx, cfg.Database)
	if err != nil {
		t.Fatalf("connect db: %v", err)
	}
	t.Cleanup(pool.Close)
	svc := conservation.NewService(pool, store.New(pool))

	open, err := svc.ListProjects(ctx, false)
	if err != nil || len(open) == 0 {
		t.Fatalf("need an open seeded project: %v", err)
	}
	orig, err := svc.GetProject(ctx, open[0].ID)
	if err != nil {
		t.Fatalf("get project: %v", err)
	}
	update := func(status store.ProjectStatus, image string) *store.ConservationProjects {
		t.Helper()
		p, err := svc.UpdateProject(ctx, orig.ID, orig.Title, orig.Description, orig.Objectives, status,
			orig.PhysicalHealthStatus, decimalutil.FromNumeric(orig.PricePerUnitMoney), orig.PricePerUnitPoints, image)
		if err != nil {
			t.Fatalf("update project: %v", err)
		}
		return p
	}
	t.Cleanup(func() { update(orig.Status, orig.ImageUrl) })

	if p := update(orig.Status, "https://example.com/new-cover.jpg"); p.ImageUrl != "https://example.com/new-cover.jpg" {
		t.Errorf("image not replaced: %q", p.ImageUrl)
	}
	if p := update(orig.Status, ""); p.ImageUrl != "https://example.com/new-cover.jpg" {
		t.Errorf("empty image_url should keep the current image, got %q", p.ImageUrl)
	}

	r := chi.NewRouter()
	pass := func(next http.Handler) http.Handler { return next }
	conservation.NewHandler(svc).RegisterRoutes(r, pass, pass)
	get := func() int {
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/app/conservation/projects/"+orig.ID.String(), nil))
		return rec.Code
	}
	if code := get(); code != http.StatusOK {
		t.Fatalf("open project detail: want 200, got %d", code)
	}
	update(store.ProjectStatusDraft, "")
	if code := get(); code != http.StatusNotFound {
		t.Errorf("draft project detail: want 404, got %d", code)
	}
}
