-- +goose Up
-- The registry of connector services and their instances (ADR 0017). Secrets
-- are encrypted by the service (AES-GCM, KNOWCEL_SECRETS_KEY) before they get
-- here; tokens are stored as SHA-256 hashes, never as given out.

-- A token an administrator hands to a connector service so that it may
-- register. Single-use: used_at is set by the registration that consumes it.
CREATE TABLE ingestion.registration_token (
    id           uuid PRIMARY KEY,
    label        text NOT NULL DEFAULT '',
    token_hash   bytea NOT NULL UNIQUE,
    created_by   text NOT NULL,
    created_at   timestamptz NOT NULL DEFAULT now(),
    expires_at   timestamptz NOT NULL,
    revoked_at   timestamptz,
    used_at      timestamptz
);

-- A connector service, registered by itself (pending until an administrator
-- approves it) or added by URL (approved).
CREATE TABLE ingestion.connector_service (
    id               uuid PRIMARY KEY,
    url              text NOT NULL UNIQUE,
    title            text NOT NULL DEFAULT '',
    kind             text NOT NULL DEFAULT '',
    description      text NOT NULL DEFAULT '',
    version          text NOT NULL DEFAULT '',
    capabilities     text[] NOT NULL DEFAULT '{}',
    complete         boolean NOT NULL DEFAULT false,
    settings_schema  jsonb NOT NULL DEFAULT '{}',
    status           text NOT NULL CHECK (status IN ('pending', 'approved', 'rejected')),
    registered       boolean NOT NULL,
    allow_http       boolean NOT NULL DEFAULT false,
    -- The bearer secret for Knowcelium's calls to the service, encrypted; NULL
    -- when the service takes none.
    secret_enc       bytea,
    -- Hash of the registration token the service registered with, which it also
    -- sends with its heartbeats (registered services only).
    token_hash       bytea UNIQUE,
    created_by       text NOT NULL DEFAULT '',
    created_at       timestamptz NOT NULL DEFAULT now(),
    last_seen_at     timestamptz
);

CREATE TABLE ingestion.connector_instance (
    id               uuid PRIMARY KEY,
    service_id       uuid NOT NULL REFERENCES ingestion.connector_service (id) ON DELETE CASCADE,
    name             text NOT NULL UNIQUE,
    owner_id         text NOT NULL,
    public           boolean NOT NULL DEFAULT false,
    team_ids         uuid[] NOT NULL DEFAULT '{}',
    sync             boolean NOT NULL DEFAULT true,
    live_search      boolean NOT NULL DEFAULT false,
    interval_seconds integer NOT NULL DEFAULT 3600,
    -- The settings without the secrets.
    settings         jsonb NOT NULL DEFAULT '{}',
    -- A JSON object of the secret settings, encrypted; NULL when it has none.
    secrets_enc      bytea,
    -- The names of the secret settings that have a value, to show without decrypting.
    secret_keys      text[] NOT NULL DEFAULT '{}',
    created_at       timestamptz NOT NULL DEFAULT now(),
    updated_at       timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX connector_instance_service_idx ON ingestion.connector_instance (service_id);

-- +goose Down
DROP TABLE ingestion.connector_instance;
DROP TABLE ingestion.connector_service;
DROP TABLE ingestion.registration_token;
