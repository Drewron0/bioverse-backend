package identity

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"time"
)

type auditStatusRecorder struct {
	http.ResponseWriter
	statusCode int
}

func (r *auditStatusRecorder) WriteHeader(code int) {
	r.statusCode = code
	r.ResponseWriter.WriteHeader(code)
}

// AdminAuditMiddleware automatically records successful admin mutations (POST/PUT/PATCH/DELETE) into audit_logs.
func AdminAuditMiddleware(svc *Service) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method == http.MethodGet || r.Method == http.MethodHead || r.Method == http.MethodOptions {
				next.ServeHTTP(w, r)
				return
			}

			rec := &auditStatusRecorder{ResponseWriter: w, statusCode: http.StatusOK}
			next.ServeHTTP(rec, r)

			if rec.statusCode < 200 || rec.statusCode >= 300 || svc == nil {
				return
			}
			adminID, ok := GetAdminIDFromContext(r.Context())
			if !ok {
				return
			}

			entityType := deriveAuditEntityType(r.URL.Path)
			metaBytes, _ := json.Marshal(map[string]any{
				"method":      r.Method,
				"path":        r.URL.Path,
				"status_code": rec.statusCode,
			})

			ip := strings.TrimSpace(r.Header.Get("X-Real-IP"))
			if ip == "" {
				ip = strings.TrimSpace(strings.Split(r.Header.Get("X-Forwarded-For"), ",")[0])
			}
			if ip == "" {
				ip = r.RemoteAddr
			}

			// Persist with bounded timeout detached from client disconnect.
			auditCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			_, _ = svc.RecordAuditLog(auditCtx, RecordAuditLogInput{
				AdminID:    &adminID,
				Action:     r.Method + " " + r.URL.Path,
				EntityType: entityType,
				NewValues:  metaBytes,
				IPAddress:  ip,
			})
		})
	}
}

func deriveAuditEntityType(path string) string {
	trimmed := strings.TrimPrefix(path, "/v1/admin/")
	parts := strings.Split(trimmed, "/")
	if len(parts) >= 2 && parts[0] != "" && parts[1] != "" {
		return parts[0] + "." + parts[1]
	}
	if len(parts) >= 1 && parts[0] != "" {
		return parts[0]
	}
	return "admin"
}
