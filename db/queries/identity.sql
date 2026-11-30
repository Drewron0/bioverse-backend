-- name: GetUserByEmail :one
SELECT id, full_name, email, is_email_verified, password_hash, google_id, 
       phone_number, date_of_birth, gender, timezone, preferred_currency_code, 
       avatar_url, referral_code, referred_by_user_id, points_balance, 
       locked_points_balance, created_at, deleted_at
FROM users
WHERE email = $1 AND deleted_at IS NULL
LIMIT 1;

-- name: GetUserByID :one
SELECT id, full_name, email, is_email_verified, password_hash, google_id, 
       phone_number, date_of_birth, gender, timezone, preferred_currency_code, 
       avatar_url, referral_code, referred_by_user_id, points_balance, 
       locked_points_balance, created_at, deleted_at
FROM users
WHERE id = $1 AND deleted_at IS NULL
LIMIT 1;

-- name: CreateUser :one
INSERT INTO users (
    id, full_name, email, password_hash, phone_number, gender, date_of_birth,
    timezone, preferred_currency_code, referral_code, referred_by_user_id
) VALUES (
    $1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11
) RETURNING id, full_name, email, phone_number, gender, date_of_birth,
            is_email_verified, timezone, preferred_currency_code, 
            referral_code, points_balance, locked_points_balance, created_at;

-- name: CreateUserStreak :one
INSERT INTO user_streaks (
    user_id, current_streak, longest_streak
) VALUES (
    $1, 0, 0
) RETURNING user_id, current_streak, longest_streak, last_streak_date, last_freeze_used_date, updated_at;

-- name: GetUserStreakByUserID :one
SELECT user_id, current_streak, longest_streak, last_streak_date, last_freeze_used_date, updated_at
FROM user_streaks
WHERE user_id = $1
LIMIT 1;

-- name: CreateUserToken :one
INSERT INTO user_tokens (
    id, user_id, token_type, token_hash, device_info, expires_at
) VALUES (
    $1, $2, $3, $4, $5, $6
) RETURNING id, user_id, token_type, token_hash, device_info, expires_at, used_at, revoked_at, created_at;

-- name: GetUserTokenByHash :one
SELECT id, user_id, token_type, token_hash, fcm_device_token, device_info, 
       expires_at, used_at, revoked_at, created_at
FROM user_tokens
WHERE token_hash = $1 AND token_type = $2
LIMIT 1;

-- name: GetUserTokenByHashForUpdate :one
SELECT id, user_id, token_type, token_hash, fcm_device_token, device_info, 
       expires_at, used_at, revoked_at, created_at
FROM user_tokens
WHERE token_hash = $1 AND token_type = $2
LIMIT 1
FOR UPDATE;

-- name: MarkUserTokenUsed :exec
UPDATE user_tokens
SET used_at = NOW()
WHERE id = $1;

-- name: RevokeUserToken :exec
UPDATE user_tokens
SET revoked_at = NOW()
WHERE id = $1;

-- name: RevokeAllUserTokensForUser :exec
UPDATE user_tokens
SET revoked_at = NOW()
WHERE user_id = $1 AND token_type = $2 AND revoked_at IS NULL;

-- name: UpdateUserProfile :one
UPDATE users
SET full_name = $2,
    phone_number = $3,
    gender = $4,
    date_of_birth = $5,
    timezone = $6,
    preferred_currency_code = $7,
    avatar_url = $8
WHERE id = $1 AND deleted_at IS NULL
RETURNING id, full_name, email, is_email_verified, password_hash, google_id, 
          phone_number, date_of_birth, gender, timezone, preferred_currency_code, 
          avatar_url, referral_code, points_balance, locked_points_balance, created_at;

-- name: UpdateUserPassword :exec
UPDATE users
SET password_hash = $2
WHERE id = $1 AND deleted_at IS NULL;

-- name: VerifyUserEmail :exec
UPDATE users
SET is_email_verified = true
WHERE id = $1 AND deleted_at IS NULL;

-- name: UpsertFCMDeviceToken :exec
INSERT INTO user_tokens (
    id, user_id, token_type, token_hash, fcm_device_token, device_info, expires_at
) VALUES (
    $1, $2, 'fcm_device', $3, $4, $5, NOW() + INTERVAL '1 year'
) ON CONFLICT (token_hash) DO UPDATE
SET fcm_device_token = EXCLUDED.fcm_device_token,
    device_info = EXCLUDED.device_info,
    expires_at = EXCLUDED.expires_at;

-- name: GetPlatformAdminByEmail :one
SELECT id, full_name, email, password_hash, role, mfa_enabled, mfa_secret_encrypted, 
       mfa_verified_at, failed_login_count, locked_until, last_login_at, is_active, created_at
FROM platform_admins
WHERE email = $1 AND is_active = true
LIMIT 1;

-- name: CreateAdminToken :one
INSERT INTO admin_tokens (
    id, admin_id, token_type, token_hash, device_info, ip_address, expires_at
) VALUES (
    $1, $2, $3, $4, $5, $6, $7
) RETURNING id, admin_id, token_type, token_hash, expires_at;

-- name: GetAdminTokenByHash :one
SELECT at.id, at.admin_id, at.token_type, at.token_hash, at.expires_at, at.used_at, at.revoked_at,
       pa.email, pa.full_name, pa.role, pa.is_active
FROM admin_tokens at
JOIN platform_admins pa ON at.admin_id = pa.id
WHERE at.token_hash = $1 AND at.token_type = $2 AND at.revoked_at IS NULL AND at.used_at IS NULL
LIMIT 1;

-- name: GetAdminTokenByHashForUpdate :one
SELECT at.id, at.admin_id, at.token_type, at.token_hash, at.expires_at, at.used_at, at.revoked_at,
       pa.email, pa.full_name, pa.role, pa.is_active
FROM admin_tokens at
JOIN platform_admins pa ON at.admin_id = pa.id
WHERE at.token_hash = $1 AND at.token_type = $2
LIMIT 1
FOR UPDATE OF at;

-- name: RevokeAdminToken :exec
UPDATE admin_tokens
SET revoked_at = NOW()
WHERE token_hash = $1;

-- name: MarkAdminTokenUsed :exec
UPDATE admin_tokens
SET used_at = NOW()
WHERE id = $1;

-- name: GetPlatformAdminByID :one
SELECT id, full_name, email, password_hash, role, mfa_enabled, mfa_secret_encrypted, 
       mfa_verified_at, failed_login_count, locked_until, last_login_at, is_active, created_at
FROM platform_admins
WHERE id = $1 AND is_active = true
LIMIT 1;

-- name: RecordAdminLoginSuccess :exec
UPDATE platform_admins
SET failed_login_count = 0,
    locked_until = NULL,
    last_login_at = NOW()
WHERE id = $1;

-- name: RecordAdminLoginFailure :one
UPDATE platform_admins
SET failed_login_count = failed_login_count + 1,
    locked_until = CASE 
        WHEN failed_login_count + 1 >= 5 THEN NOW() + INTERVAL '15 minutes' 
        ELSE locked_until 
    END
WHERE id = $1
RETURNING failed_login_count, locked_until;

-- name: UpdateAdminMFASecret :exec
UPDATE platform_admins
SET mfa_secret_encrypted = $2
WHERE id = $1;

-- name: ConfirmAdminMFA :exec
UPDATE platform_admins
SET mfa_enabled = true,
    mfa_verified_at = NOW()
WHERE id = $1;

-- name: CreateNotification :one
INSERT INTO notifications (
    id, user_id, title, body, notification_type, reference_type, reference_id, is_read, created_at
) VALUES (
    $1, $2, $3, $4, $5, $6, $7, false, NOW()
) RETURNING *;

-- name: ListNotificationsByUserID :many
SELECT * FROM notifications
WHERE user_id = $1
ORDER BY created_at DESC
LIMIT $2;

-- name: ListNotificationsByUserIDWithCursor :many
SELECT * FROM notifications
WHERE user_id = $1
  AND (sqlc.narg('cursor_created_at')::timestamptz IS NULL OR created_at < sqlc.narg('cursor_created_at')::timestamptz)
ORDER BY created_at DESC
LIMIT $2;

-- name: GetUserStats :one
SELECT 
    u.id AS user_id,
    u.points_balance AS current_points,
    COALESCE(s.current_streak, 0)::int AS current_streak,
    COALESCE(s.longest_streak, 0)::int AS longest_streak,
    COALESCE((
        SELECT SUM(d.gross_project_value) 
        FROM donations d 
        WHERE d.user_id = u.id AND d.payment_status = 'paid'
    ), 0)::numeric AS total_donations_usd,
    COALESCE((
        SELECT SUM(d.settlement_amount) 
        FROM donations d 
        WHERE d.user_id = u.id AND d.payment_status = 'paid'
    ), 0)::numeric AS total_donations_idr,
    COALESCE((
        SELECT SUM(d.unit_quantity) 
        FROM donations d 
        WHERE d.user_id = u.id AND d.payment_status = 'paid'
    ), 0)::bigint AS total_units_adopted,
    COALESCE((
        SELECT COUNT(*) 
        FROM user_mission_submissions ms 
        WHERE ms.user_id = u.id AND ms.status = 'verified'
    ), 0)::bigint AS missions_completed
FROM users u
LEFT JOIN user_streaks s ON u.id = s.user_id
WHERE u.id = $1 AND u.deleted_at IS NULL
LIMIT 1;

-- name: MarkNotificationAsRead :one
UPDATE notifications
SET is_read = true, read_at = NOW()
WHERE id = $1 AND user_id = $2
RETURNING *;

-- name: MarkAllNotificationsAsRead :exec
UPDATE notifications
SET is_read = true, read_at = NOW()
WHERE user_id = $1 AND is_read = false;

-- name: GetUserByReferralCode :one
SELECT id, full_name, email, referral_code
FROM users
WHERE referral_code = $1 AND deleted_at IS NULL
LIMIT 1;


-- name: SoftDeleteUser :exec
UPDATE users
SET deleted_at = NOW()
WHERE id = $1 AND deleted_at IS NULL;

-- name: RevokeAllUserTokensAnyType :exec
UPDATE user_tokens
SET revoked_at = NOW(),
    fcm_device_token = NULL
WHERE user_id = $1 AND revoked_at IS NULL;
