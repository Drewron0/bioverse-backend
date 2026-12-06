-- name: GetAppSetting :one
SELECT setting_key, setting_value, description, updated_at
FROM app_settings
WHERE setting_key = $1
LIMIT 1;

-- name: UpsertAppSetting :one
INSERT INTO app_settings (setting_key, setting_value, description, updated_at)
VALUES ($1, $2, $3, NOW())
ON CONFLICT (setting_key) DO UPDATE
SET setting_value = EXCLUDED.setting_value,
    description = EXCLUDED.description,
    updated_at = NOW()
RETURNING *;

-- name: RecordWebhookEvent :one
INSERT INTO webhook_events (
    id, provider, external_event_id, event_type, payload, status
) VALUES (
    $1, $2, $3, $4, $5, $6
)
ON CONFLICT (provider, external_event_id) DO NOTHING
RETURNING *;

-- name: GetWebhookEventByProviderAndExternalID :one
SELECT * FROM webhook_events
WHERE provider = $1 AND external_event_id = $2
LIMIT 1;

-- name: UpdateWebhookEventStatus :one
UPDATE webhook_events
SET status = $3,
    error_message = $4,
    processed_at = $5
WHERE provider = $1 AND external_event_id = $2
RETURNING *;


-- name: CreateAuditLog :one
INSERT INTO audit_logs (
    id, admin_id, user_id, operator_id, action, entity_type, entity_id, old_values, new_values, ip_address
) VALUES (
    $1, $2, $3, $4, $5, $6, $7, $8, $9, $10
) RETURNING *;

-- name: ListAuditLogs :many
SELECT * FROM audit_logs
WHERE (sqlc.narg('entity_type')::varchar IS NULL OR entity_type = sqlc.narg('entity_type'))
  AND (sqlc.narg('action')::varchar IS NULL OR action = sqlc.narg('action'))
ORDER BY created_at DESC
LIMIT $1 OFFSET $2;


-- name: DecayInactivePetHealth :execrows
UPDATE virtual_pets
SET health_percent = GREATEST(0, health_percent - 5)
WHERE health_percent > 0
  AND (last_interacted_at IS NULL OR last_interacted_at < NOW() - INTERVAL '24 hours');

-- name: CleanupExpiredUserTokens :execrows
DELETE FROM user_tokens
WHERE expires_at < NOW() - INTERVAL '7 days'
   OR (revoked_at IS NOT NULL AND revoked_at < NOW() - INTERVAL '7 days');

-- name: CleanupExpiredAdminTokens :execrows
DELETE FROM admin_tokens
WHERE expires_at < NOW() - INTERVAL '7 days'
   OR (revoked_at IS NOT NULL AND revoked_at < NOW() - INTERVAL '7 days');

-- name: AnonymiseDeletedUsers :execrows
UPDATE users
SET full_name = 'Deleted User',
    email = 'deleted-' || id::text || '@anonymised.bioverse.invalid',
    password_hash = NULL,
    google_id = NULL,
    phone_number = NULL,
    date_of_birth = NULL,
    avatar_url = NULL
WHERE deleted_at IS NOT NULL
  AND deleted_at < NOW() - INTERVAL '30 days'
  AND email NOT LIKE '%@anonymised.bioverse.invalid';
