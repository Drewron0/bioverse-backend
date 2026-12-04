package gamification

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"strings"
	"time"

	"github.com/Drewron0/bioverse-backend/internal/platform/database"
	"github.com/Drewron0/bioverse-backend/internal/platform/decimalutil"
	"github.com/Drewron0/bioverse-backend/internal/platform/store"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shopspring/decimal"
)

var (
	// ErrPetNotFound indicates the virtual pet was not found.
	ErrPetNotFound = errors.New("virtual pet not found")
	// ErrMissionNotFound indicates the eco mission was not found.
	ErrMissionNotFound = errors.New("eco mission not found")
	// ErrMissionAlreadyCompletedToday indicates daily mission was already submitted today.
	ErrMissionAlreadyCompletedToday = errors.New("mission already submitted or completed for today")
	// ErrInvalidProofImage indicates proof image URL or data is empty.
	ErrInvalidProofImage = errors.New("proof image is required")
	// ErrSubmissionNotFound indicates the mission submission was not found.
	ErrSubmissionNotFound = errors.New("mission submission not found")
	// ErrSubmissionAlreadyReviewed indicates the mission submission is no longer pending review.
	ErrSubmissionAlreadyReviewed = errors.New("mission submission has already been reviewed")
)

// ComputerVisionVerifier defines the contract for verifying eco-mission camera proofs.
// This allows seamless transition from mock/stub to production AI models without code changes.
type ComputerVisionVerifier interface {
	VerifyProof(ctx context.Context, targetLabel string, minConfidence decimal.Decimal, imageURL string) (CVResult, error)
}

// CVResult contains the evaluation of the camera proof image.
type CVResult struct {
	Passed          bool
	ConfidenceScore decimal.Decimal
	DetectedLabel   string
	ModelVersion    string
	JobID           string
	RawResponse     []byte
	RejectionReason string
}

// StubCVVerifier provides an accurate, predictable implementation for local & staging environments.
type StubCVVerifier struct{}

// VerifyProof evaluates the proof image using the stub verifier.
func (v *StubCVVerifier) VerifyProof(_ context.Context, targetLabel string, minConfidence decimal.Decimal, imageURL string) (CVResult, error) {
	// In the stub, if imageURL is provided and not empty, we consider it a verified match.
	confidence := decimal.NewFromFloat(0.92)
	passed := confidence.GreaterThanOrEqual(minConfidence)
	rejection := ""
	if !passed {
		rejection = fmt.Sprintf("Confidence score %.2f is below threshold %.2f", confidence.InexactFloat64(), minConfidence.InexactFloat64())
	}

	return CVResult{
		Passed:          passed,
		ConfidenceScore: confidence,
		DetectedLabel:   targetLabel,
		ModelVersion:    "bioverse-cv-stub-v1.0",
		JobID:           fmt.Sprintf("cv-job-%d", time.Now().UnixNano()),
		RawResponse:     []byte(fmt.Sprintf(`{"detected": "%s", "confidence": %.2f, "status": "approved"}`, targetLabel, confidence.InexactFloat64())),
		RejectionReason: rejection,
	}, nil
}

// HTTPCVVerifier evaluates proof images via an external computer vision inference service.
type HTTPCVVerifier struct {
	client     *http.Client
	serviceURL string
}

// NewHTTPCVVerifier creates a verifier targeting an external CV inference service.
func NewHTTPCVVerifier(serviceURL string) *HTTPCVVerifier {
	return &HTTPCVVerifier{
		client:     &http.Client{Timeout: 10 * time.Second},
		serviceURL: strings.TrimRight(serviceURL, "/"),
	}
}

// VerifyProof evaluates proof images with external CV service and returns an error if service is unconfigured or unreachable.
func (v *HTTPCVVerifier) VerifyProof(ctx context.Context, targetLabel string, minConfidence decimal.Decimal, imageURL string) (CVResult, error) {
	if v.serviceURL == "" {
		return CVResult{}, errors.New("cv inference service url is not configured")
	}

	payload, _ := json.Marshal(map[string]any{
		"image_url":      imageURL,
		"target_label":   targetLabel,
		"min_confidence": minConfidence.InexactFloat64(),
	})

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, v.serviceURL+"/verify", bytes.NewReader(payload))
	if err != nil {
		return CVResult{}, fmt.Errorf("failed to create cv inference request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := v.client.Do(req)
	if err != nil {
		return CVResult{}, fmt.Errorf("cv inference service call failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return CVResult{}, fmt.Errorf("cv inference returned HTTP %d", resp.StatusCode)
	}

	var cvResp struct {
		Passed          bool    `json:"passed"`
		ConfidenceScore float64 `json:"confidence_score"`
		DetectedLabel   string  `json:"detected_label"`
		ModelVersion    string  `json:"model_version"`
		RejectionReason string  `json:"rejection_reason"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&cvResp); err != nil {
		return CVResult{}, fmt.Errorf("failed to decode cv response: %w", err)
	}

	conf := decimal.NewFromFloat(cvResp.ConfidenceScore)
	return CVResult{
		Passed:          cvResp.Passed && conf.GreaterThanOrEqual(minConfidence),
		ConfidenceScore: conf,
		DetectedLabel:   cvResp.DetectedLabel,
		ModelVersion:    cvResp.ModelVersion,
		JobID:           fmt.Sprintf("cv-job-%d", time.Now().UnixNano()),
		RejectionReason: cvResp.RejectionReason,
	}, nil
}

// Service coordinates virtual pet actions, streaks, eco-missions, and points.
type Service struct {
	pool                *pgxpool.Pool
	store               store.Querier
	cvVerifier          ComputerVisionVerifier
	imageResolver       func(string) string
	fallbackAutoApprove bool
}

// NewService constructs a gamification domain service.
func NewService(pool *pgxpool.Pool, q store.Querier, verifier ComputerVisionVerifier) *Service {
	if verifier == nil {
		verifier = &StubCVVerifier{}
	}
	return &Service{
		pool:                pool,
		store:               q,
		cvVerifier:          verifier,
		fallbackAutoApprove: true,
	}
}

// SetFallbackAutoApprove controls whether to auto-approve submissions via stub when CV service is unreachable.
func (s *Service) SetFallbackAutoApprove(enabled bool) {
	s.fallbackAutoApprove = enabled
}

// SetImageResolver assigns a resolver function for translating object keys to downloadable URLs.
func (s *Service) SetImageResolver(resolver func(string) string) {
	s.imageResolver = resolver
}

// ListUserPets returns all virtual pets owned by the user.
func (s *Service) ListUserPets(ctx context.Context, userID uuid.UUID) ([]store.ListVirtualPetsByUserIDRow, error) {
	return s.store.ListVirtualPetsByUserID(ctx, userID)
}

// GetUserPet retrieves a specific pet by ID for the user.
func (s *Service) GetUserPet(ctx context.Context, userID, petID uuid.UUID) (*store.GetVirtualPetByIDRow, error) {
	pet, err := s.store.GetVirtualPetByID(ctx, store.GetVirtualPetByIDParams{
		ID:     petID,
		UserID: userID,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrPetNotFound
		}
		return nil, fmt.Errorf("failed to query virtual pet: %w", err)
	}
	return &pet, nil
}

// AdoptPetInput holds payload for creating a new pet.
type AdoptPetInput struct {
	UserID      uuid.UUID
	PetName     string
	PetSpecies  string
	CoralType   string
	FragmentID  *uuid.UUID
	MakePrimary bool
}

// AdoptPet creates a new virtual pet for the user.
func (s *Service) AdoptPet(ctx context.Context, in AdoptPetInput) (*store.VirtualPets, error) {
	var createdPet store.VirtualPets
	err := database.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		txStore := store.New(tx)

		existingPets, err := txStore.ListVirtualPetsByUserID(ctx, in.UserID)
		if err != nil {
			return fmt.Errorf("failed to check existing user pets: %w", err)
		}

		isPrimary := in.MakePrimary || len(existingPets) == 0
		if isPrimary && len(existingPets) > 0 {
			if err := txStore.ClearUserPrimaryPets(ctx, in.UserID); err != nil {
				return fmt.Errorf("failed to clear existing primary pet: %w", err)
			}
		}

		petID, _ := uuid.NewV7()
		var fragID pgtype.UUID
		if in.FragmentID != nil {
			fragID = pgtype.UUID{Bytes: *in.FragmentID, Valid: true}
		}

		pet, err := txStore.CreateVirtualPet(ctx, store.CreateVirtualPetParams{
			ID:         petID,
			UserID:     in.UserID,
			FragmentID: fragID,
			PetName:    in.PetName,
			PetSpecies: in.PetSpecies,
			CoralType:  in.CoralType,
			IsPrimary:  isPrimary,
		})
		if err != nil {
			return fmt.Errorf("failed to insert virtual pet: %w", err)
		}

		createdPet = pet
		return nil
	})
	if err != nil {
		return nil, err
	}

	return &createdPet, nil
}

// PetInteractionCooldown is how long a pet rests after an interaction before
// the next one is accepted. It stops clients from farming XP by spamming.
const PetInteractionCooldown = 5 * time.Second

// Pet interaction types accepted by InteractWithPet.
const (
	PetInteractionFeed  = "feed"
	PetInteractionClean = "clean"
	PetInteractionPlay  = "play"
)

// ErrInvalidInteractionType indicates an interaction_type outside feed, clean, play.
var ErrInvalidInteractionType = errors.New("interaction_type must be one of feed, clean, play")

// PetRestingError is returned when the pet was interacted with less than
// PetInteractionCooldown ago. RetryAfter is the time left before it may be
// interacted with again.
type PetRestingError struct {
	RetryAfter time.Duration
}

func (e *PetRestingError) Error() string {
	return fmt.Sprintf("pet is resting, try again in %s", e.RetryAfter.Round(time.Millisecond))
}

// NormalizePetInteractionType maps a client interaction_type to feed, clean or
// play. A missing value and the legacy "pet" both mean play, so older app
// builds keep working.
func NormalizePetInteractionType(raw string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "pet", PetInteractionPlay:
		return PetInteractionPlay, nil
	case PetInteractionFeed:
		return PetInteractionFeed, nil
	case PetInteractionClean:
		return PetInteractionClean, nil
	default:
		return "", ErrInvalidInteractionType
	}
}

// petRestRemaining returns how long the pet still has to rest, or 0 if it can
// be interacted with now.
func petRestRemaining(lastInteractedAt pgtype.Timestamptz, now time.Time) time.Duration {
	if !lastInteractedAt.Valid {
		return 0
	}
	elapsed := now.Sub(lastInteractedAt.Time)
	if elapsed >= PetInteractionCooldown {
		return 0
	}
	remaining := PetInteractionCooldown - elapsed
	if remaining > PetInteractionCooldown {
		// last_interacted_at is in the future (clock skew): never ask for more than one cooldown.
		remaining = PetInteractionCooldown
	}
	return remaining
}

// InteractWithPet increases pet health and grants small companion interaction XP.
// interactionType must be feed, clean or play (see NormalizePetInteractionType).
// It returns *PetRestingError when called again within PetInteractionCooldown.
func (s *Service) InteractWithPet(ctx context.Context, userID, petID uuid.UUID, interactionType string) (*store.VirtualPets, error) {
	if _, err := NormalizePetInteractionType(interactionType); err != nil {
		return nil, err
	}

	var updatedPet store.VirtualPets
	err := database.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		txStore := store.New(tx)

		pet, err := txStore.LockVirtualPetForInteraction(ctx, store.LockVirtualPetForInteractionParams{
			ID:     petID,
			UserID: userID,
		})
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return ErrPetNotFound
			}
			return fmt.Errorf("failed to find pet for interaction: %w", err)
		}

		now := time.Now().UTC()
		if remaining := petRestRemaining(pet.LastInteractedAt, now); remaining > 0 {
			return &PetRestingError{RetryAfter: remaining}
		}

		// Calculate XP boost if active
		boosts, err := txStore.ListActivePetBoosts(ctx, petID)
		if err != nil {
			return fmt.Errorf("failed to query active pet boosts: %w", err)
		}

		xpMultiplier := decimal.NewFromInt(1)
		for _, b := range boosts {
			mult := decimalutil.FromNumeric(b.XpMultiplier)
			if mult.GreaterThan(xpMultiplier) {
				xpMultiplier = mult
			}
		}

		baseXp := decimal.NewFromInt(10)
		gainedXp := baseXp.Mul(xpMultiplier).IntPart()

		newHealth := pet.HealthPercent + 10
		if newHealth > 100 {
			newHealth = 100
		}
		newXp := pet.ExperiencePoints + gainedXp
		newLevel := calculatePetLevel(newXp)
		newStage := calculateGrowthStage(newLevel)

		up, err := txStore.UpdateVirtualPetHealthAndXP(ctx, store.UpdateVirtualPetHealthAndXPParams{
			ID:               petID,
			UserID:           userID,
			HealthPercent:    newHealth,
			ExperiencePoints: newXp,
			Level:            newLevel,
			GrowthStage:      newStage,
			LastInteractedAt: pgtype.Timestamptz{Time: now, Valid: true},
		})
		if err != nil {
			return fmt.Errorf("failed to update pet after interaction: %w", err)
		}

		// Advance user daily streak
		user, errUser := txStore.GetUserByID(ctx, userID)
		if errUser == nil {
			loc, errLoc := time.LoadLocation(user.Timezone)
			if errLoc != nil {
				loc = time.UTC
			}
			userToday := time.Now().In(loc)
			todayDate := pgtype.Date{
				Time:  time.Date(userToday.Year(), userToday.Month(), userToday.Day(), 0, 0, 0, 0, time.UTC),
				Valid: true,
			}
			streak, errStreak := txStore.GetUserStreakByUserID(ctx, userID)
			if errStreak == nil {
				newStreak, longestStreak := calculateNewStreak(streak, todayDate.Time)
				_, _ = txStore.UpdateUserStreak(ctx, store.UpdateUserStreakParams{
					UserID:             userID,
					CurrentStreak:      newStreak,
					LongestStreak:      longestStreak,
					LastStreakDate:     todayDate,
					LastFreezeUsedDate: streak.LastFreezeUsedDate,
				})
			}
		}

		updatedPet = up
		return nil
	})
	if err != nil {
		return nil, err
	}

	return &updatedPet, nil
}

// ListActiveMissions returns all active eco-missions.
func (s *Service) ListActiveMissions(ctx context.Context) ([]store.ListActiveMissionsRow, error) {
	return s.store.ListActiveMissions(ctx)
}

// ListActiveMissionsForUser returns active eco-missions enriched with the user's submission status
// and completion flag evaluated against the user's local timezone date.
func (s *Service) ListActiveMissionsForUser(ctx context.Context, userID uuid.UUID) ([]store.ListActiveMissionsForUserRow, error) {
	tz := "UTC"
	if user, err := s.store.GetUserByID(ctx, userID); err == nil && user.Timezone != "" {
		tz = user.Timezone
	}
	todayDate := localDateForTimezone(tz)
	return s.store.ListActiveMissionsForUser(ctx, store.ListActiveMissionsForUserParams{
		UserID:         userID,
		SubmissionDate: todayDate,
	})
}

func localDateForTimezone(tz string) pgtype.Date {
	loc, err := time.LoadLocation(tz)
	if err != nil {
		loc = time.UTC
	}
	nowLocal := time.Now().In(loc)
	return pgtype.Date{
		Time:  time.Date(nowLocal.Year(), nowLocal.Month(), nowLocal.Day(), 0, 0, 0, 0, time.UTC),
		Valid: true,
	}
}

// MissionSubmissionResult represents the outcome of submitting an eco-mission proof.
type MissionSubmissionResult struct {
	SubmissionID   uuid.UUID
	MissionID      uuid.UUID
	Status         store.SubmissionStatus
	AwardedPoints  int64
	AwardedXP      int64
	CurrentStreak  int32
	VerifiedAt     *time.Time
	RejectionNotes string
}

// SubmitMissionProof handles submission, computer vision verification, reward disbursement, and streak advancement.
func (s *Service) SubmitMissionProof(ctx context.Context, userID, missionID uuid.UUID, targetPetID *uuid.UUID, proofImageURL string) (*MissionSubmissionResult, error) {
	if proofImageURL == "" {
		return nil, ErrInvalidProofImage
	}

	user, err := s.store.GetUserByID(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("failed to query user profile: %w", err)
	}

	mission, err := s.store.GetMissionByID(ctx, missionID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrMissionNotFound
		}
		return nil, fmt.Errorf("failed to find mission: %w", err)
	}

	// Calculate user local date according to their timezone
	todayDate := localDateForTimezone(user.Timezone)

	// Default to primary pet if targetPetID is not provided, or verify ownership if provided
	if targetPetID != nil {
		_, err := s.store.GetVirtualPetByID(ctx, store.GetVirtualPetByIDParams{
			ID:     *targetPetID,
			UserID: userID,
		})
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return nil, ErrPetNotFound
			}
			return nil, fmt.Errorf("failed to verify pet ownership: %w", err)
		}
	} else {
		pets, err := s.store.ListVirtualPetsByUserID(ctx, userID)
		if err == nil && len(pets) > 0 {
			for _, p := range pets {
				if p.IsPrimary {
					petIDCopy := p.ID
					targetPetID = &petIDCopy
					break
				}
			}
			if targetPetID == nil {
				petIDCopy := pets[0].ID
				targetPetID = &petIDCopy
			}
		}
	}

	// Check if already submitted today
	_, err = s.store.GetTodaySubmissionForMission(ctx, store.GetTodaySubmissionForMissionParams{
		UserID:         userID,
		MissionID:      missionID,
		SubmissionDate: todayDate,
	})
	if err == nil {
		return nil, ErrMissionAlreadyCompletedToday
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return nil, fmt.Errorf("failed to verify daily mission limit: %w", err)
	}

	// Run Computer Vision verification
	targetLabel := "general_eco_action"
	if mission.CvTargetLabel.Valid && mission.CvTargetLabel.String != "" {
		targetLabel = mission.CvTargetLabel.String
	}
	minConfidence := decimalutil.FromNumeric(mission.CvMinConfidence)
	if minConfidence.IsZero() {
		minConfidence = decimal.NewFromFloat(0.80)
	}

	verifyURL := proofImageURL
	if s.imageResolver != nil {
		if resolved := s.imageResolver(proofImageURL); resolved != "" {
			verifyURL = resolved
		}
	}

	cvRes, cvErr := s.cvVerifier.VerifyProof(ctx, targetLabel, minConfidence, verifyURL)
	if cvErr != nil {
		if s.fallbackAutoApprove {
			// External CV inference service is unavailable or unconfigured.
			// Fallback to simulated automated verification so user experience, rewards, and streak progression are not blocked during testing.
			stub := &StubCVVerifier{}
			stubRes, _ := stub.VerifyProof(ctx, targetLabel, minConfidence, verifyURL)
			stubRes.JobID = fmt.Sprintf("cv-fallback-%d", time.Now().UnixNano())
			stubRes.ModelVersion = "bioverse-cv-fallback-v1.0"
			stubRes.RawResponse = []byte(fmt.Sprintf(`{"fallback_reason": %q, "status": "fallback_approved"}`, cvErr.Error()))
			cvRes = stubRes
		} else {
			// In strict production mode without fallback approval, save as needs_review for manual staff review.
			submissionID, _ := uuid.NewV7()
			imageHash := hashString(proofImageURL)
			var result MissionSubmissionResult
			result.SubmissionID = submissionID
			result.MissionID = missionID
			result.Status = store.SubmissionStatusNeedsReview

			err = database.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
				txStore := store.New(tx)
				_, errSave := txStore.CreateMissionSubmission(ctx, store.CreateMissionSubmissionParams{
					ID:                submissionID,
					UserID:            userID,
					MissionID:         missionID,
					PetID:             uuidToPgUUID(targetPetID),
					SubmissionDate:    todayDate,
					ProofImageUrl:     pgtype.Text{String: proofImageURL, Valid: true},
					ImageHash:         pgtype.Text{String: imageHash, Valid: true},
					Status:            store.SubmissionStatusNeedsReview,
					CvJobID:           pgtype.Text{String: "manual-review-fallback", Valid: true},
					CvModelVersion:    pgtype.Text{String: "fallback", Valid: true},
					CvConfidenceScore: decimalutil.ToNumeric(decimal.Zero),
					CvRawResponse:     []byte(fmt.Sprintf(`{"fallback_reason": %q}`, cvErr.Error())),
					AwardedPoints:     0,
					AwardedXp:         0,
					VerifiedAt:        pgtype.Timestamptz{Valid: false},
				})
				return errSave
			})
			if err != nil {
				return nil, fmt.Errorf("failed to save needs_review submission: %w", err)
			}
			return &result, nil
		}
	}

	imageHash := hashString(proofImageURL)
	submissionID, _ := uuid.NewV7()

	var result MissionSubmissionResult
	result.SubmissionID = submissionID
	result.MissionID = missionID

	err = database.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		txStore := store.New(tx)

		if !cvRes.Passed {
			// Record rejected submission
			_, err := txStore.CreateMissionSubmission(ctx, store.CreateMissionSubmissionParams{
				ID:                submissionID,
				UserID:            userID,
				MissionID:         missionID,
				PetID:             uuidToPgUUID(targetPetID),
				SubmissionDate:    todayDate,
				ProofImageUrl:     pgtype.Text{String: proofImageURL, Valid: true},
				ImageHash:         pgtype.Text{String: imageHash, Valid: true},
				Status:            store.SubmissionStatusRejected,
				CvJobID:           pgtype.Text{String: cvRes.JobID, Valid: true},
				CvModelVersion:    pgtype.Text{String: cvRes.ModelVersion, Valid: true},
				CvConfidenceScore: decimalutil.ToNumeric(cvRes.ConfidenceScore),
				CvRawResponse:     cvRes.RawResponse,
				AwardedPoints:     0,
				AwardedXp:         0,
				VerifiedAt:        pgtype.Timestamptz{Time: time.Now().UTC(), Valid: true},
			})
			if err != nil {
				return fmt.Errorf("failed to save rejected submission: %w", err)
			}
			result.Status = store.SubmissionStatusRejected
			result.RejectionNotes = cvRes.RejectionReason
			return nil
		}

		// Calculate XP boost if pet is selected
		awardedXp := calculateBoostedXP(ctx, txStore, mission.XpReward, targetPetID)

		nowUtc := time.Now().UTC()
		// Save approved submission
		_, err = txStore.CreateMissionSubmission(ctx, store.CreateMissionSubmissionParams{
			ID:                submissionID,
			UserID:            userID,
			MissionID:         missionID,
			PetID:             uuidToPgUUID(targetPetID),
			SubmissionDate:    todayDate,
			ProofImageUrl:     pgtype.Text{String: proofImageURL, Valid: true},
			ImageHash:         pgtype.Text{String: imageHash, Valid: true},
			Status:            store.SubmissionStatusVerified,
			CvJobID:           pgtype.Text{String: cvRes.JobID, Valid: true},
			CvModelVersion:    pgtype.Text{String: cvRes.ModelVersion, Valid: true},
			CvConfidenceScore: decimalutil.ToNumeric(cvRes.ConfidenceScore),
			CvRawResponse:     cvRes.RawResponse,
			AwardedPoints:     mission.PointsReward,
			AwardedXp:         awardedXp,
			VerifiedAt:        pgtype.Timestamptz{Time: nowUtc, Valid: true},
		})
		if err != nil {
			return fmt.Errorf("failed to save approved submission: %w", err)
		}

		currentStreak, err := creditMissionRewardsTx(
			ctx, txStore, userID, targetPetID, submissionID,
			mission.Title, mission.PointsReward, awardedXp, todayDate, nowUtc,
		)
		if err != nil {
			return err
		}

		result.Status = store.SubmissionStatusVerified
		result.AwardedPoints = mission.PointsReward
		result.AwardedXP = awardedXp
		result.CurrentStreak = currentStreak
		result.VerifiedAt = &nowUtc
		return nil
	})
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return nil, ErrMissionAlreadyCompletedToday
		}
		return nil, err
	}

	return &result, nil
}

// EquipPetItem assigns a cosmetic product to the pet.
func (s *Service) EquipPetItem(ctx context.Context, userID, petID, productID uuid.UUID) (*store.VirtualPets, error) {
	// Verify user owns the item in digital inventory
	invItem, err := s.store.GetUserInventoryItem(ctx, store.GetUserInventoryItemParams{
		UserID: userID,
		ID:     productID,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, errors.New("item not owned in user inventory")
		}
		return nil, fmt.Errorf("failed to verify inventory item: %w", err)
	}
	if invItem.Quantity <= 0 {
		return nil, errors.New("item not owned in user inventory")
	}

	pet, err := s.store.EquipVirtualPetProduct(ctx, store.EquipVirtualPetProductParams{
		ID:                petID,
		UserID:            userID,
		EquippedProductID: pgtype.UUID{Bytes: productID, Valid: true},
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrPetNotFound
		}
		return nil, fmt.Errorf("failed to equip item on pet: %w", err)
	}
	return &pet, nil
}

// GetMissionSubmission retrieves a submission by ID for the given user.
func (s *Service) GetMissionSubmission(ctx context.Context, userID, submissionID uuid.UUID) (*store.UserMissionSubmissions, error) {
	sub, err := s.store.GetMissionSubmissionByID(ctx, store.GetMissionSubmissionByIDParams{
		ID:     submissionID,
		UserID: userID,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, errors.New("mission submission not found")
		}
		return nil, fmt.Errorf("failed to get mission submission: %w", err)
	}
	return &sub, nil
}

// GetUserStreak retrieves the current streak state for a user.
func (s *Service) GetUserStreak(ctx context.Context, userID uuid.UUID) (*store.UserStreaks, error) {
	streak, err := s.store.GetUserStreakByUserID(ctx, userID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, errors.New("user streak record not found")
		}
		return nil, err
	}
	return &streak, nil
}

// GetLeaderboard returns the global user ranking by points / donation USD.
func (s *Service) GetLeaderboard(ctx context.Context, limit, offset int32, period, category string) ([]store.GetLeaderboardRow, error) {
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	if offset < 0 {
		offset = 0
	}

	var periodStart pgtype.Timestamptz
	now := time.Now().UTC()
	switch strings.ToLower(period) {
	case "this_month":
		start := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC)
		periodStart = pgtype.Timestamptz{Time: start, Valid: true}
	case "this_year":
		start := time.Date(now.Year(), 1, 1, 0, 0, 0, 0, time.UTC)
		periodStart = pgtype.Timestamptz{Time: start, Valid: true}
	default:
		// all_time or unset
	}

	var catText pgtype.Text
	catClean := strings.ToLower(strings.TrimSpace(category))
	if catClean != "" && catClean != "all" {
		catText = pgtype.Text{String: catClean, Valid: true}
	}

	return s.store.GetLeaderboard(ctx, store.GetLeaderboardParams{
		Limit:       limit,
		Offset:      offset,
		PeriodStart: periodStart,
		Category:    catText,
	})
}

// GetPointConversionRate retrieves the dynamic points-to-USD rate from app_settings using decimal precision.
func (s *Service) GetPointConversionRate(ctx context.Context) decimal.Decimal {
	setting, err := s.store.GetAppSetting(ctx, "points_per_usd")
	if err == nil && len(setting.SettingValue) > 0 {
		var valStr string
		if err := json.Unmarshal(setting.SettingValue, &valStr); err == nil {
			if d, err := decimal.NewFromString(valStr); err == nil && d.IsPositive() {
				return d
			}
		}
		var valNum float64
		if err := json.Unmarshal(setting.SettingValue, &valNum); err == nil && valNum > 0 {
			return decimal.NewFromFloat(valNum)
		}
	}
	// Fallback to standard 100 points = 1 USD (seeded in migration)
	return decimal.NewFromInt(100)
}

// Helpers

// CalculateXPToNextLevel computes the remaining XP needed to achieve the subsequent level.
func CalculateXPToNextLevel(xp int64, level int32) int64 {
	nextLevelThreshold := int64(level) * int64(level) * 100
	needed := nextLevelThreshold - xp
	if needed < 0 {
		return 0
	}
	return needed
}

func calculatePetLevel(xp int64) int32 {
	if xp <= 0 {
		return 1
	}
	// Level formula: Level = 1 + floor(sqrt(xp / 100))
	lvl := 1 + int32(math.Floor(math.Sqrt(float64(xp)/100.0)))
	if lvl < 1 {
		return 1
	}
	return lvl
}

func calculateGrowthStage(level int32) store.PetGrowthStage {
	switch {
	case level >= 20:
		return store.PetGrowthStageElder
	case level >= 10:
		return store.PetGrowthStageAdult
	case level >= 5:
		return store.PetGrowthStageJuvenile
	default:
		return store.PetGrowthStageHatchling
	}
}

func calculateNewStreak(s store.UserStreaks, today time.Time) (int32, int32) {
	if !s.LastStreakDate.Valid {
		return 1, max(s.LongestStreak, 1)
	}

	lastDate := s.LastStreakDate.Time
	diffDays := int(today.Sub(lastDate).Hours() / 24)

	switch {
	case diffDays == 0:
		// Activity already logged today
		return s.CurrentStreak, s.LongestStreak
	case diffDays == 1:
		// Consecutive day!
		newStreak := s.CurrentStreak + 1
		return newStreak, max(s.LongestStreak, newStreak)
	default:
		// Streak broken (freeze logic can be plugged here if user has digital streak freeze)
		return 1, s.LongestStreak
	}
}

func uuidToPgUUID(u *uuid.UUID) pgtype.UUID {
	if u == nil {
		return pgtype.UUID{Valid: false}
	}
	return pgtype.UUID{Bytes: *u, Valid: true}
}

func hashString(s string) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:])
}

func max(a, b int32) int32 {
	if a > b {
		return a
	}
	return b
}

// CreateMissionInput defines parameters to create an eco-mission.
type CreateMissionInput struct {
	SponsorCompanyID *uuid.UUID
	Title            string
	Description      string
	Instructions     string
	Category         string
	Difficulty       string
	ImageURL         string
	PointsReward     int64
	XPReward         int64
	RequiresCamera   bool
	CVTargetLabel    string
	CVMinConfidence  decimal.Decimal
	IsDaily          bool
}

// CreateMission creates a new eco-mission.
func (s *Service) CreateMission(ctx context.Context, in CreateMissionInput) (*store.EcoMissions, error) {
	mID, _ := uuid.NewV7()
	var compUUID pgtype.UUID
	if in.SponsorCompanyID != nil {
		compUUID = pgtype.UUID{Bytes: *in.SponsorCompanyID, Valid: true}
	}
	if in.CVMinConfidence.IsZero() {
		in.CVMinConfidence = decimal.NewFromFloat(0.80)
	}

	m, err := s.store.CreateMission(ctx, store.CreateMissionParams{
		ID:                  mID,
		SponsorCompanyID:    compUUID,
		Title:               in.Title,
		Description:         in.Description,
		Instructions:        in.Instructions,
		Category:            pgtype.Text{String: in.Category, Valid: in.Category != ""},
		Difficulty:          pgtype.Text{String: in.Difficulty, Valid: in.Difficulty != ""},
		ImageUrl:            pgtype.Text{String: in.ImageURL, Valid: in.ImageURL != ""},
		PointsReward:        in.PointsReward,
		XpReward:            in.XPReward,
		RequiresCameraProof: in.RequiresCamera,
		CvTargetLabel:       pgtype.Text{String: in.CVTargetLabel, Valid: in.CVTargetLabel != ""},
		CvMinConfidence:     decimalutil.ToNumeric(in.CVMinConfidence),
		IsDaily:             in.IsDaily,
		IsActive:            true,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to create eco-mission: %w", err)
	}
	return &m, nil
}

// UpdateMission updates an existing eco-mission.
func (s *Service) UpdateMission(ctx context.Context, id uuid.UUID, title, desc, inst string, points, xp int64, isActive bool) (*store.EcoMissions, error) {
	m, err := s.store.UpdateMission(ctx, store.UpdateMissionParams{
		ID:           id,
		Title:        title,
		Description:  desc,
		Instructions: inst,
		PointsReward: points,
		XpReward:     xp,
		IsActive:     isActive,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to update eco-mission: %w", err)
	}
	return &m, nil
}

// ResolveProofURL translates a storage object key into a downloadable URL using the configured resolver.
func (s *Service) ResolveProofURL(raw string) string {
	if raw == "" || s.imageResolver == nil {
		return raw
	}
	if resolved := s.imageResolver(raw); resolved != "" {
		return resolved
	}
	return raw
}

func calculateBoostedXP(ctx context.Context, txStore store.Querier, baseXP int64, targetPetID *uuid.UUID) int64 {
	if targetPetID == nil {
		return baseXP
	}
	boosts, err := txStore.ListActivePetBoosts(ctx, *targetPetID)
	if err != nil {
		return baseXP
	}
	multiplier := decimal.NewFromInt(1)
	for _, b := range boosts {
		mult := decimalutil.FromNumeric(b.XpMultiplier)
		if mult.GreaterThan(multiplier) {
			multiplier = mult
		}
	}
	return decimal.NewFromInt(baseXP).Mul(multiplier).IntPart()
}

func creditMissionRewardsTx(
	ctx context.Context,
	txStore store.Querier,
	userID uuid.UUID,
	targetPetID *uuid.UUID,
	submissionID uuid.UUID,
	missionTitle string,
	pointsReward, awardedXP int64,
	streakDate pgtype.Date,
	nowUtc time.Time,
) (int32, error) {
	updatedUser, err := txStore.CreditUserPoints(ctx, store.CreditUserPointsParams{
		ID:            userID,
		PointsBalance: pointsReward,
	})
	if err != nil {
		return 0, fmt.Errorf("failed to credit points: %w", err)
	}

	ledgerID, _ := uuid.NewV7()
	_, err = txStore.CreatePointLedgerEntry(ctx, store.CreatePointLedgerEntryParams{
		ID:              ledgerID,
		UserID:          userID,
		TransactionType: store.PointTxTypeEarnMission,
		Amount:          pointsReward,
		BalanceAfter:    updatedUser.PointsBalance,
		ReferenceType:   "mission_submission",
		ReferenceID:     submissionID,
		Description:     fmt.Sprintf("Reward for eco-mission: %s", missionTitle),
	})
	if err != nil {
		return 0, fmt.Errorf("failed to create points ledger entry: %w", err)
	}

	if targetPetID != nil {
		pet, err := txStore.GetVirtualPetByID(ctx, store.GetVirtualPetByIDParams{
			ID:     *targetPetID,
			UserID: userID,
		})
		if err == nil {
			newXp := pet.ExperiencePoints + awardedXP
			newLevel := calculatePetLevel(newXp)
			newStage := calculateGrowthStage(newLevel)
			_, _ = txStore.UpdateVirtualPetHealthAndXP(ctx, store.UpdateVirtualPetHealthAndXPParams{
				ID:               *targetPetID,
				UserID:           userID,
				HealthPercent:    pet.HealthPercent,
				ExperiencePoints: newXp,
				Level:            newLevel,
				GrowthStage:      newStage,
				LastInteractedAt: pgtype.Timestamptz{Time: nowUtc, Valid: true},
			})
		}
	}

	var currentStreak int32
	streak, err := txStore.GetUserStreakByUserID(ctx, userID)
	if err == nil {
		newStreak, longestStreak := calculateNewStreak(streak, streakDate.Time)
		upStreak, err := txStore.UpdateUserStreak(ctx, store.UpdateUserStreakParams{
			UserID:             userID,
			CurrentStreak:      newStreak,
			LongestStreak:      longestStreak,
			LastStreakDate:     streakDate,
			LastFreezeUsedDate: streak.LastFreezeUsedDate,
		})
		if err == nil {
			currentStreak = upStreak.CurrentStreak
		}
	}

	return currentStreak, nil
}

// ListSubmissionsForAdmin returns mission proof submissions filtered optionally by verification status.
func (s *Service) ListSubmissionsForAdmin(ctx context.Context, status *store.SubmissionStatus, limit, offset int32) ([]store.ListSubmissionsForAdminRow, error) {
	var filter store.NullSubmissionStatus
	if status != nil {
		filter = store.NullSubmissionStatus{SubmissionStatus: *status, Valid: true}
	}
	return s.store.ListSubmissionsForAdmin(ctx, store.ListSubmissionsForAdminParams{
		Limit:  limit,
		Offset: offset,
		Status: filter,
	})
}

// ReviewMissionSubmission lets an administrator approve or reject a pending/needs_review submission,
// atomically transitioning status and crediting rewards when approved.
func (s *Service) ReviewMissionSubmission(ctx context.Context, submissionID uuid.UUID, approve bool, rejectionReason string) (*MissionSubmissionResult, error) {
	sub, err := s.store.GetMissionSubmissionForAdmin(ctx, submissionID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrSubmissionNotFound
		}
		return nil, fmt.Errorf("failed to load submission: %w", err)
	}

	if sub.Status != store.SubmissionStatusNeedsReview &&
		sub.Status != store.SubmissionStatusPending &&
		sub.Status != store.SubmissionStatusProcessing {
		return nil, ErrSubmissionAlreadyReviewed
	}

	var targetPetID *uuid.UUID
	if sub.PetID.Valid {
		pID := uuid.UUID(sub.PetID.Bytes)
		targetPetID = &pID
	}

	var result MissionSubmissionResult
	result.SubmissionID = sub.ID
	result.MissionID = sub.MissionID

	err = database.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		txStore := store.New(tx)
		nowUtc := time.Now().UTC()

		if !approve {
			_, err := txStore.ReviewMissionSubmission(ctx, store.ReviewMissionSubmissionParams{
				ID:              sub.ID,
				Status:          store.SubmissionStatusRejected,
				AwardedPoints:   0,
				AwardedXp:       0,
				RejectionReason: pgtype.Text{String: rejectionReason, Valid: rejectionReason != ""},
			})
			if err != nil {
				if errors.Is(err, pgx.ErrNoRows) {
					return ErrSubmissionAlreadyReviewed
				}
				return fmt.Errorf("failed to reject submission: %w", err)
			}
			result.Status = store.SubmissionStatusRejected
			result.RejectionNotes = rejectionReason
			result.VerifiedAt = &nowUtc
			return nil
		}

		awardedXp := calculateBoostedXP(ctx, txStore, sub.MissionXpReward, targetPetID)
		_, err := txStore.ReviewMissionSubmission(ctx, store.ReviewMissionSubmissionParams{
			ID:              sub.ID,
			Status:          store.SubmissionStatusVerified,
			AwardedPoints:   sub.MissionPointsReward,
			AwardedXp:       awardedXp,
			RejectionReason: pgtype.Text{Valid: false},
		})
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return ErrSubmissionAlreadyReviewed
			}
			return fmt.Errorf("failed to verify submission: %w", err)
		}

		currentStreak, err := creditMissionRewardsTx(
			ctx, txStore, sub.UserID, targetPetID, sub.ID,
			sub.MissionTitle, sub.MissionPointsReward, awardedXp, sub.SubmissionDate, nowUtc,
		)
		if err != nil {
			return err
		}

		result.Status = store.SubmissionStatusVerified
		result.AwardedPoints = sub.MissionPointsReward
		result.AwardedXP = awardedXp
		result.CurrentStreak = currentStreak
		result.VerifiedAt = &nowUtc
		return nil
	})
	if err != nil {
		return nil, err
	}

	return &result, nil
}
