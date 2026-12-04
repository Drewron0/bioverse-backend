package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func preflight(t *testing.T, allowed []string, origin string) string {
	t.Helper()
	h := CORSConfig(allowed)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	req := httptest.NewRequest(http.MethodOptions, "/v1/admin/conservation/projects", nil)
	req.Header.Set("Origin", origin)
	req.Header.Set("Access-Control-Request-Method", http.MethodGet)
	req.Header.Set("Access-Control-Request-Headers", "Authorization")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec.Header().Get("Access-Control-Allow-Origin")
}

func TestCORSAllowsListedOriginsOnly(t *testing.T) {
	allowed := []string{"http://localhost:5173"}
	if got := preflight(t, allowed, "http://localhost:5173"); got != "http://localhost:5173" {
		t.Errorf("listed origin not allowed, got %q", got)
	}
	if got := preflight(t, allowed, "https://evil.example.com"); got != "" {
		t.Errorf("unlisted origin allowed: %q", got)
	}
}

func TestCORSEmptyListDeniesEverything(t *testing.T) {
	// go-chi/cors treats an empty list as "allow all"; we must not.
	if got := preflight(t, []string{}, "https://evil.example.com"); got != "" {
		t.Errorf("empty allow-list must deny, got %q", got)
	}
}

func TestCORSPortWildcard(t *testing.T) {
	allowed := []string{"http://localhost:*"}
	if got := preflight(t, allowed, "http://localhost:51234"); got != "http://localhost:51234" {
		t.Errorf("localhost wildcard should match any port, got %q", got)
	}
	if got := preflight(t, allowed, "http://example.com"); got != "" {
		t.Errorf("wildcard leaked to another host: %q", got)
	}
}
