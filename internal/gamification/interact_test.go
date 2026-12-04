package gamification_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Drewron0/bioverse-backend/internal/gamification"
	"github.com/Drewron0/bioverse-backend/internal/identity"
	"github.com/Drewron0/bioverse-backend/internal/platform/config"
	"github.com/Drewron0/bioverse-backend/internal/platform/database"
	"github.com/Drewron0/bioverse-backend/internal/platform/store"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestNormalizePetInteractionType(t *testing.T) {
	cases := map[string]string{
		"":        gamification.PetInteractionPlay,
		"play":    gamification.PetInteractionPlay,
		"pet":     gamification.PetInteractionPlay,
		" Feed ":  gamification.PetInteractionFeed,
		"feed":    gamification.PetInteractionFeed,
		"clean":   gamification.PetInteractionClean,
		"CLEAN":   gamification.PetInteractionClean,
		"dance":   "",
		"feed;--": "",
	}
	for in, want := range cases {
		got, err := gamification.NormalizePetInteractionType(in)
		if want == "" {
			if !errors.Is(err, gamification.ErrInvalidInteractionType) {
				t.Errorf("%q: expected ErrInvalidInteractionType, got %q, %v", in, got, err)
			}
			continue
		}
		if err != nil || got != want {
			t.Errorf("%q: expected %q, got %q (err %v)", in, want, got, err)
		}
	}
}

// interactFixture creates a user with one pet against the local database.
func interactFixture(t *testing.T) (*pgxpool.Pool, *gamification.Service, uuid.UUID, uuid.UUID) {
	t.Helper()
	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("failed to load config: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	pool, err := database.NewPool(ctx, cfg.Database)
	if err != nil {
		t.Fatalf("failed to connect to db: %v", err)
	}
	t.Cleanup(pool.Close)

	q := store.New(pool)
	identitySvc := identity.NewService(pool, q, cfg, nil, nil)
	svc := gamification.NewService(pool, q, nil)

	authRes, err := identitySvc.Register(ctx, identity.RegisterInput{
		FullName: "Pet Cooldown Tester",
		Email:    fmt.Sprintf("pet_cooldown_%d@bioverse.test", time.Now().UnixNano()),
		Password: "SecurePassword123!",
	})
	if err != nil {
		t.Fatalf("failed to register user: %v", err)
	}
	userID := authRes.User.ID

	pet, err := svc.AdoptPet(ctx, gamification.AdoptPetInput{
		UserID:      userID,
		PetName:     "Rehat",
		PetSpecies:  "turtle",
		CoralType:   "Acropora",
		MakePrimary: true,
	})
	if err != nil {
		t.Fatalf("failed to adopt pet: %v", err)
	}
	return pool, svc, userID, pet.ID
}

// rewindLastInteraction moves the pet's last interaction into the past so the
// cooldown has elapsed without the test having to sleep.
func rewindLastInteraction(t *testing.T, pool *pgxpool.Pool, petID uuid.UUID, by time.Duration) {
	t.Helper()
	_, err := pool.Exec(context.Background(),
		`UPDATE virtual_pets SET last_interacted_at = last_interacted_at - make_interval(secs => $2) WHERE id = $1`,
		petID, by.Seconds())
	if err != nil {
		t.Fatalf("failed to rewind last_interacted_at: %v", err)
	}
}

func TestInteractWithPetCooldown(t *testing.T) {
	pool, svc, userID, petID := interactFixture(t)
	ctx := context.Background()

	first, err := svc.InteractWithPet(ctx, userID, petID, gamification.PetInteractionFeed)
	if err != nil {
		t.Fatalf("first interaction failed: %v", err)
	}
	xpAfterFirst := first.ExperiencePoints

	// Spamming right away must be refused and must not grant XP.
	_, err = svc.InteractWithPet(ctx, userID, petID, gamification.PetInteractionPlay)
	var resting *gamification.PetRestingError
	if !errors.As(err, &resting) {
		t.Fatalf("expected PetRestingError on second interaction, got %v", err)
	}
	if resting.RetryAfter <= 0 || resting.RetryAfter > gamification.PetInteractionCooldown {
		t.Errorf("RetryAfter out of range: %v", resting.RetryAfter)
	}

	// Invalid types are rejected before touching the pet.
	if _, err := svc.InteractWithPet(ctx, userID, petID, "dance"); !errors.Is(err, gamification.ErrInvalidInteractionType) {
		t.Errorf("expected ErrInvalidInteractionType, got %v", err)
	}

	// After the cooldown the pet accepts interactions again.
	rewindLastInteraction(t, pool, petID, gamification.PetInteractionCooldown+time.Second)
	second, err := svc.InteractWithPet(ctx, userID, petID, gamification.PetInteractionClean)
	if err != nil {
		t.Fatalf("interaction after cooldown failed: %v", err)
	}
	if second.ExperiencePoints <= xpAfterFirst {
		t.Errorf("expected XP to grow after cooldown: before %d, after %d", xpAfterFirst, second.ExperiencePoints)
	}

	// Someone else's pet looks like a missing pet.
	if _, err := svc.InteractWithPet(ctx, uuid.New(), petID, gamification.PetInteractionPlay); !errors.Is(err, gamification.ErrPetNotFound) {
		t.Errorf("expected ErrPetNotFound for foreign user, got %v", err)
	}
}

func TestInteractPetHandler(t *testing.T) {
	pool, svc, userID, petID := interactFixture(t)

	asUser := func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ctx := context.WithValue(r.Context(), identity.UserIDContextKey, userID)
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
	r := chi.NewRouter()
	gamification.NewHandler(svc).RegisterRoutes(r, asUser, asUser)

	call := func(body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/v1/app/pets/"+petID.String()+"/interact", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		return rec
	}

	// Unknown type: 400 problem+json.
	if rec := call(`{"interaction_type":"dance"}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for unknown type, got %d: %s", rec.Code, rec.Body.String())
	}

	// Legacy client with no body: treated as play.
	rec := call("")
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for empty body, got %d: %s", rec.Code, rec.Body.String())
	}

	// Immediately again (legacy "pet" value): 429 PET_RESTING with Retry-After.
	rec = call(`{"interaction_type":"pet"}`)
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("expected 429 while resting, got %d: %s", rec.Code, rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/problem+json" {
		t.Errorf("expected problem+json, got %q", ct)
	}
	retryAfter, err := strconv.Atoi(rec.Header().Get("Retry-After"))
	if err != nil || retryAfter < 1 || retryAfter > int(gamification.PetInteractionCooldown.Seconds()) {
		t.Errorf("bad Retry-After header %q", rec.Header().Get("Retry-After"))
	}
	var problem struct {
		Code   string `json:"code"`
		Status int    `json:"status"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &problem); err != nil || problem.Code != "PET_RESTING" || problem.Status != 429 {
		t.Errorf("unexpected problem body %s (err %v)", rec.Body.String(), err)
	}

	rewindLastInteraction(t, pool, petID, gamification.PetInteractionCooldown+time.Second)
	if rec := call(`{"interaction_type":"feed"}`); rec.Code != http.StatusOK {
		t.Fatalf("expected 200 after cooldown, got %d: %s", rec.Code, rec.Body.String())
	}
}
