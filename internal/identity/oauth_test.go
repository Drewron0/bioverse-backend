package identity

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Drewron0/bioverse-backend/internal/platform/config"
	"google.golang.org/api/idtoken"
)

func TestValidateGoogleIDToken_MultiAudience(t *testing.T) {
	webClientID := "web-client-123.apps.googleusercontent.com"
	androidClientID := "android-client-456.apps.googleusercontent.com"

	svc := &Service{
		config: &config.Config{
			OAuth: config.OAuthConfig{
				GoogleClientID: webClientID + ", " + androidClientID,
			},
		},
		googleVerifier: func(_ context.Context, idToken, audience string) (*idtoken.Payload, error) {
			if idToken == "android-tok" && audience == androidClientID {
				return &idtoken.Payload{
					Issuer:   "https://accounts.google.com",
					Audience: androidClientID,
					Expires:  time.Now().Add(time.Hour).Unix(),
					Claims: map[string]any{
						"email":          "althaf@bioverse.id",
						"email_verified": true,
						"name":           "Althaf Hilmi",
					},
				}, nil
			}
			if idToken == "web-tok" && audience == webClientID {
				return &idtoken.Payload{
					Issuer:   "accounts.google.com",
					Audience: webClientID,
					Expires:  time.Now().Add(time.Hour).Unix(),
					Claims: map[string]any{
						"email":          "web@bioverse.id",
						"email_verified": true,
						"name":           "Web User",
					},
				}, nil
			}
			return nil, errors.New("audience mismatch")
		},
	}

	email, name, err := svc.validateGoogleIDToken(context.Background(), "android-tok")
	if err != nil {
		t.Fatalf("expected android token to validate, got error: %v", err)
	}
	if email != "althaf@bioverse.id" || name != "Althaf Hilmi" {
		t.Errorf("unexpected claims: email=%q name=%q", email, name)
	}

	email, _, err = svc.validateGoogleIDToken(context.Background(), "web-tok")
	if err != nil || email != "web@bioverse.id" {
		t.Fatalf("expected web token to validate, got email=%q err=%v", email, err)
	}

	if _, _, err := svc.validateGoogleIDToken(context.Background(), "unknown-tok"); err == nil {
		t.Fatalf("expected unknown audience token to fail")
	}
}
