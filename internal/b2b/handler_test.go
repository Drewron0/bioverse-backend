package b2b

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
)

func TestB2BPortalRoutes_RequireAuthentication(t *testing.T) {
	r := chi.NewRouter()
	h := NewHandler(NewService(nil, nil))
	noop := func(next http.Handler) http.Handler { return next }
	h.RegisterRoutes(r, noop, noop)

	routes := []struct {
		method string
		path   string
		body   string
	}{
		{http.MethodGet, "/v1/b2b/dashboard", ""},
		{http.MethodGet, "/v1/b2b/metrics", ""},
		{http.MethodGet, "/v1/b2b/metrics/export", ""},
		{http.MethodGet, "/v1/b2b/reports", ""},
		{http.MethodPost, "/v1/b2b/reports/generate", `{"fiscal_year":2026,"fiscal_quarter":4}`},
		{http.MethodGet, "/v1/b2b/visual-proof", ""},
		{http.MethodGet, "/v1/b2b/surveys", ""},
		{http.MethodGet, "/v1/b2b/media-archive.zip", ""},
		{http.MethodGet, "/v1/b2b/brand-assets", ""},
		{http.MethodGet, "/v1/b2b/pr-kit", ""},
		{http.MethodGet, "/v1/b2b/contracts", ""},
		{http.MethodGet, "/v1/b2b/invoices", ""},
		{http.MethodGet, "/v1/b2b/service-requests", ""},
		{http.MethodPost, "/v1/b2b/service-requests", `{}`},
		{http.MethodGet, "/v1/b2b/settings", ""},
		{http.MethodPatch, "/v1/b2b/settings", `{}`},
		{http.MethodGet, "/v1/b2b/members", ""},
		{http.MethodPost, "/v1/b2b/members", `{}`},
	}

	for _, rt := range routes {
		t.Run(rt.method+"_"+rt.path, func(t *testing.T) {
			req := httptest.NewRequest(rt.method, rt.path, strings.NewReader(rt.body))
			rec := httptest.NewRecorder()
			r.ServeHTTP(rec, req)
			if rec.Code != http.StatusUnauthorized {
				t.Errorf("%s %s without user context: got status %d, want 401", rt.method, rt.path, rec.Code)
			}
		})
	}
}

func TestB2BAdminRoutes_InvalidUUIDReturns400(t *testing.T) {
	r := chi.NewRouter()
	h := NewHandler(NewService(nil, nil))
	noop := func(next http.Handler) http.Handler { return next }
	// Mount admin handlers directly to test UUID validation
	r.Post("/v1/admin/b2b/companies/{id}/invoices", h.handleAdminCreateInvoice)
	r.Post("/v1/admin/b2b/invoices/{id}/mark-paid", h.handleAdminMarkInvoicePaid)
	r.Patch("/v1/admin/b2b/contracts/{id}/status", h.handleAdminUpdateContractStatus)
	r.Post("/v1/admin/b2b/companies/{id}/pr-assets", h.handleAdminCreatePRAsset)
	r.Patch("/v1/admin/b2b/reports/{id}/auditor-status", h.handleAdminUpdateReportStatus)

	cases := []struct {
		method string
		path   string
	}{
		{http.MethodPost, "/v1/admin/b2b/companies/bad-uuid/invoices"},
		{http.MethodPost, "/v1/admin/b2b/invoices/bad-uuid/mark-paid"},
		{http.MethodPatch, "/v1/admin/b2b/contracts/bad-uuid/status"},
		{http.MethodPost, "/v1/admin/b2b/companies/bad-uuid/pr-assets"},
		{http.MethodPatch, "/v1/admin/b2b/reports/bad-uuid/auditor-status"},
	}

	for _, tc := range cases {
		req := httptest.NewRequest(tc.method, tc.path, strings.NewReader(`{}`))
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		if rec.Code != http.StatusBadRequest {
			t.Errorf("%s %s: got status %d, want 400", tc.method, tc.path, rec.Code)
		}
	}
	_ = noop
}
