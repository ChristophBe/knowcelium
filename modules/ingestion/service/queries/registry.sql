-- The registry of connector services, instances and registration tokens. The
-- server decides who may call; no query takes a user except to record who
-- created a row.

-- name: CreateRegistrationToken :one
INSERT INTO ingestion.registration_token (id, label, token_hash, created_by, expires_at)
VALUES ($1, $2, $3, $4, $5)
RETURNING *;

-- RevokeRegistrationToken revokes an unused token; no row when it is unknown or used.
-- name: RevokeRegistrationToken :one
UPDATE ingestion.registration_token SET revoked_at = coalesce(revoked_at, now())
WHERE id = $1 AND used_at IS NULL
RETURNING id;

-- ConsumeRegistrationToken marks a token used when it exists, is not expired,
-- revoked or used: one atomic statement, so a token registers at most once.
-- No row means the token is refused.
-- name: ConsumeRegistrationToken :one
UPDATE ingestion.registration_token SET used_at = now()
WHERE token_hash = $1 AND used_at IS NULL AND revoked_at IS NULL AND expires_at > now()
RETURNING *;

-- name: CreateConnectorService :one
INSERT INTO ingestion.connector_service (
    id, url, title, kind, description, version, capabilities, complete, settings_schema,
    status, registered, allow_http, secret_enc, token_hash, created_by, last_seen_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, now())
RETURNING *;

-- name: GetConnectorService :one
SELECT * FROM ingestion.connector_service WHERE id = $1;

-- name: GetConnectorServiceByToken :one
SELECT * FROM ingestion.connector_service WHERE token_hash = $1;

-- Pending services first, then by title.
-- name: ListConnectorServices :many
SELECT * FROM ingestion.connector_service
ORDER BY (status = 'pending') DESC, title, id;

-- SetConnectorServiceStatus approves or rejects a service. Approving stores the
-- secret for calls to it (encrypted).
-- name: SetConnectorServiceStatus :one
UPDATE ingestion.connector_service
SET status = sqlc.arg(status), allow_http = sqlc.arg(allow_http),
    secret_enc = coalesce(sqlc.narg(secret_enc)::bytea, secret_enc)
WHERE id = sqlc.arg(id)
RETURNING *;

-- RecordConnectorServiceInfo stores what /v1/info said, on a heartbeat or when
-- the service is seen again.
-- name: RecordConnectorServiceInfo :one
UPDATE ingestion.connector_service
SET title = $2, kind = $3, description = $4, version = $5, capabilities = $6,
    complete = $7, settings_schema = $8, last_seen_at = now()
WHERE id = $1
RETURNING *;

-- name: DeleteConnectorService :execrows
DELETE FROM ingestion.connector_service WHERE id = $1;

-- name: CreateConnectorInstance :one
INSERT INTO ingestion.connector_instance (
    id, service_id, name, owner_id, public, team_ids, sync, live_search, interval_seconds, settings, secrets_enc, secret_keys)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12)
RETURNING *;

-- name: GetConnectorInstance :one
SELECT * FROM ingestion.connector_instance WHERE id = $1;

-- name: ListConnectorInstances :many
SELECT * FROM ingestion.connector_instance ORDER BY name;

-- name: ListInstancesOfApprovedServices :many
SELECT i.* FROM ingestion.connector_instance i
JOIN ingestion.connector_service s ON s.id = i.service_id
WHERE s.status = 'approved'
ORDER BY i.name;

-- name: UpdateConnectorInstance :one
UPDATE ingestion.connector_instance
SET name = $2, public = $3, team_ids = $4, sync = $5, live_search = $6, interval_seconds = $7,
    settings = $8, secrets_enc = $9, secret_keys = $10, updated_at = now()
WHERE id = $1
RETURNING *;

-- name: DeleteConnectorInstance :execrows
DELETE FROM ingestion.connector_instance WHERE id = $1;
