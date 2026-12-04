package fieldops

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/Drewron0/bioverse-backend/internal/platform/crypto"
	"github.com/Drewron0/bioverse-backend/internal/platform/database"
	"github.com/Drewron0/bioverse-backend/internal/platform/decimalutil"
	"github.com/Drewron0/bioverse-backend/internal/platform/store"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shopspring/decimal"
)

var (
	// ErrOperatorNotFound indicates field operator not found.
	ErrOperatorNotFound = errors.New("field operator not found")
	// ErrDuplicateNIK indicates operator with same NIK already registered.
	ErrDuplicateNIK = errors.New("operator with this NIK is already registered")
	// ErrInvalidMilestoneMonth indicates milestone month is not 1, 3, or 6.
	ErrInvalidMilestoneMonth = errors.New("milestone month must be 1, 3, or 6")
	// ErrPayoutNotFound indicates payout record not found.
	ErrPayoutNotFound = errors.New("payout record not found")
	// ErrInvalidPayoutStatusTransition indicates illegal status change.
	ErrInvalidPayoutStatusTransition = errors.New("invalid payout status transition")
	// ErrPayoutNotApproved indicates payout cannot be disbursed without prior approval.
	ErrPayoutNotApproved = errors.New("payout must be approved before disbursement")
	// ErrMediaURLRequired indicates the milestone media has no media_url.
	ErrMediaURLRequired = errors.New("media_url is required")
	// ErrMediaProjectNotFound indicates project_id is missing or unknown.
	ErrMediaProjectNotFound = errors.New("project not found")
	// ErrMediaUnitConflict indicates both coral_fragment_id and donation_id were sent.
	ErrMediaUnitConflict = errors.New("send coral_fragment_id or donation_id, not both")
	// ErrMediaUnitNotInProject indicates the unit does not belong to the project
	// (or the donation is unpaid, or a donation unit was sent for a coral project).
	ErrMediaUnitNotInProject = errors.New("unit does not belong to this project")
)

// Service provides domain logic for field operations, operator KYC, work logs, and payouts.
type Service struct {
	pool          *pgxpool.Pool
	store         store.Querier
	encryptionKey string
	hmacSecret    string
}

// NewService constructs a field operations service.
func NewService(pool *pgxpool.Pool, q store.Querier, encKey, hmacSec string) *Service {
	return &Service{
		pool:          pool,
		store:         q,
		encryptionKey: encKey,
		hmacSecret:    hmacSec,
	}
}

// RegisterOperatorInput defines input for onboarding a field operator.
type RegisterOperatorInput struct {
	ZoneID                uuid.UUID
	GroupID               *uuid.UUID
	FullName              string
	PhoneNumber           string
	Email                 string
	OperatorRole          store.OperatorRole
	NIK                   string
	BankCode              string
	BankAccountNumber     string
	BankAccountHolder     string
	RatePerPlantingIDR    decimal.Decimal
	RatePerMaintenanceIDR decimal.Decimal
}

// RegisterOperator encrypts KYC sensitive data and creates operator profile.
func (s *Service) RegisterOperator(ctx context.Context, in RegisterOperatorInput) (*store.FieldOperators, error) {
	nikHash := crypto.GenerateSearchableHash(in.NIK, s.hmacSecret)

	// Check duplicate NIK via blinded HMAC
	_, err := s.store.GetFieldOperatorByNIKHash(ctx, pgtype.Text{String: nikHash, Valid: true})
	if err == nil {
		return nil, ErrDuplicateNIK
	}

	encryptedNIK, err := crypto.Encrypt([]byte(in.NIK), s.encryptionKey)
	if err != nil {
		return nil, fmt.Errorf("failed to encrypt NIK: %w", err)
	}

	encryptedBank, err := crypto.Encrypt([]byte(in.BankAccountNumber), s.encryptionKey)
	if err != nil {
		return nil, fmt.Errorf("failed to encrypt bank account: %w", err)
	}

	opID, _ := uuid.NewV7()
	var groupID pgtype.UUID
	if in.GroupID != nil {
		groupID = pgtype.UUID{Bytes: *in.GroupID, Valid: true}
	}

	op, err := s.store.CreateFieldOperator(ctx, store.CreateFieldOperatorParams{
		ID:                    opID,
		ZoneID:                in.ZoneID,
		GroupID:               groupID,
		VerifiedByAdminID:     pgtype.UUID{Valid: false},
		FullName:              in.FullName,
		CanLogin:              false,
		Email:                 pgtype.Text{String: in.Email, Valid: in.Email != ""},
		PhoneNumber:           in.PhoneNumber,
		PasswordHash:          pgtype.Text{Valid: false},
		OperatorRole:          in.OperatorRole,
		NikEncrypted:          encryptedNIK,
		NikHmac:               pgtype.Text{String: nikHash, Valid: true},
		KycStatus:             store.KycVerificationStatusVerified,
		BankCode:              pgtype.Text{String: in.BankCode, Valid: in.BankCode != ""},
		BankAccountEncrypted:  encryptedBank,
		BankAccountHolder:     pgtype.Text{String: in.BankAccountHolder, Valid: in.BankAccountHolder != ""},
		RatePerPlantingIdr:    decimalutil.ToNumeric(in.RatePerPlantingIDR),
		RatePerMaintenanceIdr: decimalutil.ToNumeric(in.RatePerMaintenanceIDR),
		IsActive:              true,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to create operator: %w", err)
	}

	return &op, nil
}

// GetOperator retrieves an operator by ID.
func (s *Service) GetOperator(ctx context.Context, id uuid.UUID) (*store.FieldOperators, error) {
	op, err := s.store.GetFieldOperatorByID(ctx, id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrOperatorNotFound
		}
		return nil, err
	}
	return &op, nil
}

// RecordWorkLogInput defines payload for field operator work logs.
type RecordWorkLogInput struct {
	OperatorID      uuid.UUID
	ProjectID       uuid.UUID
	SpiderFrameID   *uuid.UUID
	CoralFragmentID *uuid.UUID
	TaskType        store.OperatorTaskType
	UnitsCompleted  int32
	FeeEarnedIDR    decimal.Decimal
	ProofImageURL   string
	WorkDate        time.Time
}

// RecordWorkLog logs an operational restoration task completed on the ground.
func (s *Service) RecordWorkLog(ctx context.Context, in RecordWorkLogInput) (*store.OperatorWorkLogs, error) {
	if in.UnitsCompleted <= 0 {
		return nil, errors.New("units_completed must be positive")
	}

	op, err := s.store.GetFieldOperatorByID(ctx, in.OperatorID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrOperatorNotFound
		}
		return nil, fmt.Errorf("failed to fetch operator: %w", err)
	}

	var rate decimal.Decimal
	if in.TaskType == store.OperatorTaskTypePlanting {
		rate = decimalutil.FromNumeric(op.RatePerPlantingIdr)
	} else {
		rate = decimalutil.FromNumeric(op.RatePerMaintenanceIdr)
	}
	feeEarned := rate.Mul(decimal.NewFromInt(int64(in.UnitsCompleted)))

	logID, _ := uuid.NewV7()
	var frameID pgtype.UUID
	if in.SpiderFrameID != nil {
		frameID = pgtype.UUID{Bytes: *in.SpiderFrameID, Valid: true}
	}
	var fragID pgtype.UUID
	if in.CoralFragmentID != nil {
		fragID = pgtype.UUID{Bytes: *in.CoralFragmentID, Valid: true}
	}

	log, err := s.store.CreateOperatorWorkLog(ctx, store.CreateOperatorWorkLogParams{
		ID:                 logID,
		OperatorID:         in.OperatorID,
		EnteredByAdminID:   pgtype.UUID{Valid: false},
		ProjectID:          pgtype.UUID{Bytes: in.ProjectID, Valid: true},
		SpiderFrameID:      frameID,
		CoralFragmentID:    fragID,
		TaskType:           in.TaskType,
		UnitsCompleted:     in.UnitsCompleted,
		FeeEarnedIdr:       decimalutil.ToNumeric(feeEarned),
		ProofImageUrl:      in.ProofImageURL,
		VerificationStatus: store.SubmissionStatusVerified,
		WorkDate:           pgtype.Timestamptz{Time: in.WorkDate, Valid: true},
	})
	if err != nil {
		return nil, fmt.Errorf("failed to create work log: %w", err)
	}

	return &log, nil
}

// RecordMediaEvidenceInput holds milestone photo updates.
type RecordMediaEvidenceInput struct {
	ProjectID       uuid.UUID
	SpiderFrameID   *uuid.UUID
	CoralFragmentID *uuid.UUID
	// DonationID targets a mangrove/tree unit (one paid donation).
	DonationID        *uuid.UUID
	UploadedByAdminID *uuid.UUID
	CompanyID         *uuid.UUID
	MilestoneMonth    int32
	MilestoneTitle    string
	MediaURL          string
	RawArchiveURL     string
	ImageBase64       string
	Latitude          decimal.Decimal
	Longitude         decimal.Decimal
	DepthMeters       decimal.Decimal
	CapturedAt        time.Time
	Notes             string
}

// validateMediaTarget checks that the project exists and that the optional
// unit (coral fragment or mangrove/tree donation) belongs to it.
func (s *Service) validateMediaTarget(ctx context.Context, in RecordMediaEvidenceInput) error {
	if in.CoralFragmentID != nil && in.DonationID != nil {
		return ErrMediaUnitConflict
	}
	if in.ProjectID == uuid.Nil {
		return ErrMediaProjectNotFound
	}
	project, err := s.store.GetConservationProjectByID(ctx, in.ProjectID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrMediaProjectNotFound
		}
		return fmt.Errorf("failed to load project: %w", err)
	}

	if in.CoralFragmentID != nil {
		frag, err := s.store.GetCoralFragmentByID(ctx, *in.CoralFragmentID)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return ErrMediaUnitNotInProject
			}
			return fmt.Errorf("failed to load coral fragment: %w", err)
		}
		if frag.ProjectID != project.ID {
			return ErrMediaUnitNotInProject
		}
	}

	if in.DonationID != nil {
		if project.Category == store.ProjectCategoryCoral {
			// Coral donations are split into fragments; target the fragment instead.
			return ErrMediaUnitNotInProject
		}
		d, err := s.store.GetDonationByID(ctx, *in.DonationID)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return ErrMediaUnitNotInProject
			}
			return fmt.Errorf("failed to load donation: %w", err)
		}
		if d.ProjectID != project.ID || d.PaymentStatus != store.PaymentStatusPaid {
			return ErrMediaUnitNotInProject
		}
	}
	return nil
}

// RecordMediaEvidence stores milestone photo updates (months 1, 3, 6) and extracts GPS/EXIF metadata if image payload is provided.
func (s *Service) RecordMediaEvidence(ctx context.Context, in RecordMediaEvidenceInput) (*store.MediaEvidences, error) {
	if in.MilestoneMonth != 1 && in.MilestoneMonth != 3 && in.MilestoneMonth != 6 {
		return nil, ErrInvalidMilestoneMonth
	}
	if strings.TrimSpace(in.MediaURL) == "" {
		return nil, ErrMediaURLRequired
	}
	if err := s.validateMediaTarget(ctx, in); err != nil {
		return nil, err
	}

	lat := in.Latitude
	lon := in.Longitude
	var exifBytes []byte
	if strings.TrimSpace(in.ImageBase64) != "" {
		if exifMeta, err := ExtractEXIFFromBase64(in.ImageBase64); err == nil && exifMeta != nil {
			exifBytes = exifMeta.MarshalJSONBytes()
			if exifMeta.HasGPS && lat.IsZero() && lon.IsZero() {
				lat = decimal.NewFromFloat(exifMeta.Latitude).Round(7)
				lon = decimal.NewFromFloat(exifMeta.Longitude).Round(7)
			}
		}
	}

	evID, _ := uuid.NewV7()
	var frameID pgtype.UUID
	if in.SpiderFrameID != nil {
		frameID = pgtype.UUID{Bytes: *in.SpiderFrameID, Valid: true}
	}
	var fragID pgtype.UUID
	if in.CoralFragmentID != nil {
		fragID = pgtype.UUID{Bytes: *in.CoralFragmentID, Valid: true}
	}
	var compID pgtype.UUID
	if in.CompanyID != nil {
		compID = pgtype.UUID{Bytes: *in.CompanyID, Valid: true}
	}
	var donationID pgtype.UUID
	if in.DonationID != nil {
		donationID = pgtype.UUID{Bytes: *in.DonationID, Valid: true}
	}
	var adminID pgtype.UUID
	if in.UploadedByAdminID != nil {
		adminID = pgtype.UUID{Bytes: *in.UploadedByAdminID, Valid: true}
	}

	subtitle := fmt.Sprintf("Milestone Month %d Growth Update", in.MilestoneMonth)
	if in.Notes != "" {
		subtitle = in.Notes
	}

	ev, err := s.store.CreateMediaEvidence(ctx, store.CreateMediaEvidenceParams{
		ID:                   evID,
		ProjectID:            pgtype.UUID{Bytes: in.ProjectID, Valid: true},
		SpiderFrameID:        frameID,
		CoralFragmentID:      fragID,
		CompanyID:            compID,
		CapturedByOperatorID: pgtype.UUID{Valid: false},
		UploadedByAdminID:    adminID,
		MediaType:            store.EvidenceMediaTypePhoto,
		MilestoneMonth:       pgtype.Int4{Int32: in.MilestoneMonth, Valid: true},
		MilestoneTitle:       pgtype.Text{String: in.MilestoneTitle, Valid: true},
		SubtitleMetrics:      pgtype.Text{String: subtitle, Valid: true},
		MediaUrl:             in.MediaURL,
		GpsLatitude:          decimalutil.ToNumeric(lat),
		GpsLongitude:         decimalutil.ToNumeric(lon),
		DepthMeters:          decimalutil.ToNumeric(in.DepthMeters),
		IsVerifiedHealthy:    true,
		CapturedAt:           pgtype.Timestamptz{Time: in.CapturedAt, Valid: true},
		DonationID:           donationID,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to save media evidence: %w", err)
	}

	if in.CoralFragmentID != nil {
		if err := s.store.UpdateCoralFragmentLatestPhoto(ctx, store.UpdateCoralFragmentLatestPhotoParams{
			ID:              *in.CoralFragmentID,
			LatestPhotoUrl:  pgtype.Text{String: in.MediaURL, Valid: true},
			LastMonitoredAt: pgtype.Timestamptz{Time: in.CapturedAt, Valid: true},
		}); err != nil {
			return nil, fmt.Errorf("failed to update coral fragment photo: %w", err)
		}
	}

	if s.pool != nil && (len(exifBytes) > 0 || strings.TrimSpace(in.RawArchiveURL) != "") {
		var rawArchive pgtype.Text
		if strings.TrimSpace(in.RawArchiveURL) != "" {
			rawArchive = pgtype.Text{String: strings.TrimSpace(in.RawArchiveURL), Valid: true}
		}
		_, _ = s.pool.Exec(ctx, `
			UPDATE media_evidences
			SET exif_metadata = COALESCE($2::jsonb, exif_metadata),
			    raw_archive_url = COALESCE($3, raw_archive_url)
			WHERE id = $1
		`, ev.ID, nullableJSON(exifBytes), rawArchive)
		if len(exifBytes) > 0 {
			ev.ExifMetadata = exifBytes
		}
		if rawArchive.Valid {
			ev.RawArchiveUrl = rawArchive
		}
	}

	return &ev, nil
}

func nullableJSON(b []byte) *string {
	if len(b) == 0 {
		return nil
	}
	s := string(b)
	return &s
}

// RecordTelemetryInput holds oceanographic sensor measurements for subsea monitoring zones.
type RecordTelemetryInput struct {
	ZoneID                  uuid.UUID
	SpiderFrameID           *uuid.UUID
	EnteredByAdminID        *uuid.UUID
	WaterTemperatureCelsius decimal.Decimal
	TemperatureStatus       string
	SalinityPSU             decimal.Decimal
	VisibilityMeters        decimal.Decimal
	CameraStationCode       string
	RecordedAt              time.Time
}

// RecordTelemetry persists a subsea oceanographic sensor log.
func (s *Service) RecordTelemetry(ctx context.Context, in RecordTelemetryInput) (*store.SubseaTelemetryLogs, error) {
	if s.pool == nil {
		return nil, errors.New("database pool not initialized")
	}
	id, _ := uuid.NewV7()
	var frameID pgtype.UUID
	if in.SpiderFrameID != nil {
		frameID = pgtype.UUID{Bytes: *in.SpiderFrameID, Valid: true}
	}
	var adminID pgtype.UUID
	if in.EnteredByAdminID != nil {
		adminID = pgtype.UUID{Bytes: *in.EnteredByAdminID, Valid: true}
	}
	tempStatus := strings.TrimSpace(in.TemperatureStatus)
	if tempStatus == "" {
		tempStatus = "Normal"
		if in.WaterTemperatureCelsius.GreaterThan(decimal.NewFromFloat(30.0)) {
			tempStatus = "Elevated"
		} else if in.WaterTemperatureCelsius.LessThan(decimal.NewFromFloat(24.0)) {
			tempStatus = "Cool"
		}
	}
	recordedAt := in.RecordedAt
	if recordedAt.IsZero() {
		recordedAt = time.Now().UTC()
	}

	row := s.pool.QueryRow(ctx, `
		INSERT INTO subsea_telemetry_logs (
			id, zone_id, spider_frame_id, entered_by_admin_id,
			water_temperature_celsius, temperature_status, salinity_psu,
			visibility_meters, camera_station_code, recorded_at
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
		RETURNING id, zone_id, spider_frame_id, recorded_by_operator_id, entered_by_admin_id,
		          water_temperature_celsius, temperature_status, salinity_psu,
		          visibility_meters, camera_station_code, recorded_at, created_at
	`, id, in.ZoneID, frameID, adminID,
		decimalutil.ToNumeric(in.WaterTemperatureCelsius),
		pgtype.Text{String: tempStatus, Valid: true},
		decimalutil.ToNumeric(in.SalinityPSU),
		decimalutil.ToNumeric(in.VisibilityMeters),
		pgtype.Text{String: strings.TrimSpace(in.CameraStationCode), Valid: strings.TrimSpace(in.CameraStationCode) != ""},
		pgtype.Timestamptz{Time: recordedAt, Valid: true},
	)
	var out store.SubseaTelemetryLogs
	err := row.Scan(
		&out.ID, &out.ZoneID, &out.SpiderFrameID, &out.RecordedByOperatorID, &out.EnteredByAdminID,
		&out.WaterTemperatureCelsius, &out.TemperatureStatus, &out.SalinityPsu,
		&out.VisibilityMeters, &out.CameraStationCode, &out.RecordedAt, &out.CreatedAt,
	)
	if err != nil {
		return nil, fmt.Errorf("failed to record telemetry log: %w", err)
	}
	return &out, nil
}

// ListTelemetryByZone retrieves the most recent oceanographic sensor logs for a conservation zone.
func (s *Service) ListTelemetryByZone(ctx context.Context, zoneID uuid.UUID, limit int32) ([]store.SubseaTelemetryLogs, error) {
	if s.pool == nil {
		return nil, errors.New("database pool not initialized")
	}
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	rows, err := s.pool.Query(ctx, `
		SELECT id, zone_id, spider_frame_id, recorded_by_operator_id, entered_by_admin_id,
		       water_temperature_celsius, temperature_status, salinity_psu,
		       visibility_meters, camera_station_code, recorded_at, created_at
		FROM subsea_telemetry_logs
		WHERE zone_id = $1
		ORDER BY recorded_at DESC
		LIMIT $2
	`, zoneID, limit)
	if err != nil {
		return nil, fmt.Errorf("failed to list telemetry logs: %w", err)
	}
	defer rows.Close()
	var items []store.SubseaTelemetryLogs
	for rows.Next() {
		var item store.SubseaTelemetryLogs
		if err := rows.Scan(
			&item.ID, &item.ZoneID, &item.SpiderFrameID, &item.RecordedByOperatorID, &item.EnteredByAdminID,
			&item.WaterTemperatureCelsius, &item.TemperatureStatus, &item.SalinityPsu,
			&item.VisibilityMeters, &item.CameraStationCode, &item.RecordedAt, &item.CreatedAt,
		); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

// CreatePayoutInput defines parameters for creating an operator payout batch.
type CreatePayoutInput struct {
	IdempotencyKey   string
	OperatorID       uuid.UUID
	PeriodStart      time.Time
	PeriodEnd        time.Time
	GrossAmountIDR   *decimal.Decimal
	UnitsPlanted     *int32
	MaintenanceTasks *int32
}

// CreatePayout creates a settlement payout batch for an operator, calculating totals from verified work logs if available.
func (s *Service) CreatePayout(ctx context.Context, operatorID uuid.UUID, periodStart, periodEnd time.Time, grossAmountIDR decimal.Decimal, unitsPlanted, maintenanceTasks int32) (*store.OperatorPayouts, error) {
	return s.CreatePayoutWithInput(ctx, CreatePayoutInput{
		OperatorID:       operatorID,
		PeriodStart:      periodStart,
		PeriodEnd:        periodEnd,
		GrossAmountIDR:   &grossAmountIDR,
		UnitsPlanted:     &unitsPlanted,
		MaintenanceTasks: &maintenanceTasks,
	})
}

// CreatePayoutWithInput calculates and initializes an operator payout batch in draft status with idempotency protection.
func (s *Service) CreatePayoutWithInput(ctx context.Context, in CreatePayoutInput) (*store.OperatorPayouts, error) {
	if in.IdempotencyKey == "" {
		in.IdempotencyKey = fmt.Sprintf("payout-%s-%s-%s", in.OperatorID.String(), in.PeriodStart.Format("20060102"), in.PeriodEnd.Format("20060102"))
	}

	// Idempotency check: if payout already exists for this idempotency key, return it
	existing, err := s.store.GetOperatorPayoutByIdempotencyKey(ctx, in.IdempotencyKey)
	if err == nil {
		return &existing, nil
	}

	op, err := s.store.GetFieldOperatorByID(ctx, in.OperatorID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrOperatorNotFound
		}
		return nil, fmt.Errorf("failed to query operator: %w", err)
	}

	startPg := pgtype.Timestamptz{Time: in.PeriodStart, Valid: true}
	endPg := pgtype.Timestamptz{Time: in.PeriodEnd.Add(23*time.Hour + 59*time.Minute + 59*time.Second), Valid: true}

	summary, err := s.store.GetOperatorVerifiedWorkLogsSummary(ctx, store.GetOperatorVerifiedWorkLogsSummaryParams{
		OperatorID: in.OperatorID,
		WorkDate:   startPg,
		WorkDate_2: endPg,
	})
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return nil, fmt.Errorf("failed to calculate work logs summary: %w", err)
	}

	var unitsPlanted int32
	var maintenanceTasks int32
	var grossAmountIDR decimal.Decimal

	if summary.UnitsPlanted > 0 || summary.MaintenanceTasks > 0 {
		unitsPlanted = summary.UnitsPlanted
		maintenanceTasks = summary.MaintenanceTasks
		totalFee := decimalutil.FromNumeric(summary.TotalFeeEarnedIdr)
		plantingRate := decimalutil.FromNumeric(op.RatePerPlantingIdr)
		maintRate := decimalutil.FromNumeric(op.RatePerMaintenanceIdr)
		calculated := plantingRate.Mul(decimal.NewFromInt(int64(unitsPlanted))).Add(maintRate.Mul(decimal.NewFromInt(int64(maintenanceTasks))))
		if totalFee.IsPositive() {
			grossAmountIDR = totalFee
		} else {
			grossAmountIDR = calculated
		}
	}

	payoutID, _ := uuid.NewV7()
	var createdPayout store.OperatorPayouts
	err = database.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		txStore := store.New(tx)

		p, err := txStore.CreateOperatorPayout(ctx, store.CreateOperatorPayoutParams{
			ID:                    payoutID,
			IdempotencyKey:        in.IdempotencyKey,
			OperatorID:            in.OperatorID,
			ApprovedByAdminID:     pgtype.UUID{Valid: false},
			PeriodStart:           pgtype.Date{Time: in.PeriodStart, Valid: true},
			PeriodEnd:             pgtype.Date{Time: in.PeriodEnd, Valid: true},
			TotalUnitsPlanted:     unitsPlanted,
			TotalMaintenanceTasks: maintenanceTasks,
			GrossAmountIdr:        decimalutil.ToNumeric(grossAmountIDR),
			TransferFeeIdr:        decimalutil.ToNumeric(decimal.Zero),
			NetDisbursedIdr:       decimalutil.ToNumeric(grossAmountIDR),
			PayoutGatewayProvider: "xendit",
			Status:                store.PayoutStatusDraft,
		})
		if err != nil {
			return fmt.Errorf("failed to create operator payout: %w", err)
		}

		_ = txStore.LinkWorkLogsToPayout(ctx, store.LinkWorkLogsToPayoutParams{
			PayoutID:   pgtype.UUID{Bytes: payoutID, Valid: true},
			OperatorID: in.OperatorID,
			WorkDate:   startPg,
			WorkDate_2: endPg,
		})

		createdPayout = p
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("payout transaction failed: %w", err)
	}

	return &createdPayout, nil
}

// ApprovePayout advances payout status from draft or pending_approval to approved.
func (s *Service) ApprovePayout(ctx context.Context, payoutID uuid.UUID, adminID *uuid.UUID) (*store.OperatorPayouts, error) {
	current, err := s.store.GetOperatorPayoutByID(ctx, payoutID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrPayoutNotFound
		}
		return nil, fmt.Errorf("failed to get operator payout: %w", err)
	}

	if current.Status == store.PayoutStatusApproved {
		return &current, nil
	}
	if current.Status != store.PayoutStatusDraft && current.Status != store.PayoutStatusPendingApproval {
		return nil, ErrInvalidPayoutStatusTransition
	}

	var adminUUID pgtype.UUID
	if adminID != nil {
		adminUUID = pgtype.UUID{Bytes: *adminID, Valid: true}
	}

	now := time.Now().UTC()
	payout, err := s.store.UpdateOperatorPayoutStatus(ctx, store.UpdateOperatorPayoutStatusParams{
		ID:                payoutID,
		Status:            store.PayoutStatusApproved,
		ApprovedByAdminID: adminUUID,
		ApprovedAt:        pgtype.Timestamptz{Time: now, Valid: true},
		ExpectedStatus:    store.NullPayoutStatus{PayoutStatus: current.Status, Valid: true},
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrInvalidPayoutStatusTransition
		}
		return nil, fmt.Errorf("failed to approve operator payout: %w", err)
	}
	return &payout, nil
}

// DisbursePayout records disbursement execution for an approved payout batch.
func (s *Service) DisbursePayout(ctx context.Context, payoutID uuid.UUID, externalDisbursementID string) (*store.OperatorPayouts, error) {
	current, err := s.store.GetOperatorPayoutByID(ctx, payoutID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrPayoutNotFound
		}
		return nil, fmt.Errorf("failed to get operator payout: %w", err)
	}

	if current.Status == store.PayoutStatusDisbursed {
		return &current, nil
	}
	if current.Status != store.PayoutStatusApproved && current.Status != store.PayoutStatusProcessing {
		return nil, ErrPayoutNotApproved
	}

	if externalDisbursementID == "" {
		externalDisbursementID = fmt.Sprintf("disb-xen-%d", time.Now().UnixNano())
	}
	now := time.Now().UTC()
	payout, err := s.store.UpdateOperatorPayoutStatus(ctx, store.UpdateOperatorPayoutStatusParams{
		ID:                     payoutID,
		Status:                 store.PayoutStatusDisbursed,
		DisbursedAt:            pgtype.Timestamptz{Time: now, Valid: true},
		ExternalDisbursementID: pgtype.Text{String: externalDisbursementID, Valid: true},
		ExpectedStatus:         store.NullPayoutStatus{PayoutStatus: current.Status, Valid: true},
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrPayoutNotApproved
		}
		return nil, fmt.Errorf("failed to disburse operator payout: %w", err)
	}
	return &payout, nil
}
