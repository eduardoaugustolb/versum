CREATE TABLE users (
    id TEXT PRIMARY KEY,
    email_ciphertext BYTEA NOT NULL,
    email_lookup_hmac BYTEA NOT NULL UNIQUE,
    email_encryption_key_version SMALLINT NOT NULL CHECK (email_encryption_key_version > 0),
    email_lookup_key_version SMALLINT NOT NULL CHECK (email_lookup_key_version > 0),
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    confirmed_at TIMESTAMPTZ
);

CREATE INDEX users_unconfirmed_created_idx
    ON users (created_at, id)
    WHERE confirmed_at IS NULL;

CREATE TABLE terms_versions (
    id TEXT PRIMARY KEY,
    version TEXT NOT NULL UNIQUE CHECK (length(trim(version)) > 0),
    title TEXT NOT NULL CHECK (length(trim(title)) > 0),
    content TEXT NOT NULL CHECK (length(trim(content)) > 0),
    content_sha256 BYTEA NOT NULL CHECK (octet_length(content_sha256) = 32),
    published_at TIMESTAMPTZ NOT NULL,
    is_active BOOLEAN NOT NULL DEFAULT FALSE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX terms_versions_active_idx
    ON terms_versions (published_at DESC)
    WHERE is_active;

CREATE TABLE login_tokens (
    id TEXT PRIMARY KEY,
    token_hash BYTEA NOT NULL UNIQUE,
    user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    expires_at TIMESTAMPTZ NOT NULL CHECK (expires_at > created_at),
    consumed_at TIMESTAMPTZ,
    terms_version_id TEXT NOT NULL REFERENCES terms_versions(id),
    invalidated_at TIMESTAMPTZ,
    CONSTRAINT login_tokens_terminal_state CHECK (
        NOT (consumed_at IS NOT NULL AND invalidated_at IS NOT NULL)
    )
);

CREATE INDEX login_tokens_user_created_idx ON login_tokens (user_id, created_at);
CREATE INDEX login_tokens_expires_idx ON login_tokens (expires_at);

CREATE TABLE sessions (
    id TEXT PRIMARY KEY,
    secret_hash BYTEA NOT NULL UNIQUE,
    user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    revoked_at TIMESTAMPTZ,
    expires_at TIMESTAMPTZ NOT NULL CHECK (expires_at > created_at),
    last_used_at TIMESTAMPTZ,
    family_id TEXT NOT NULL CHECK (length(trim(family_id)) > 0),
    replaced_by_session_id TEXT REFERENCES sessions(id) DEFERRABLE INITIALLY DEFERRED,
    ip_address TEXT NOT NULL DEFAULT '',
    user_agent TEXT NOT NULL DEFAULT '',
    CONSTRAINT sessions_replacement_state CHECK (replaced_by_session_id IS NULL OR (replaced_by_session_id <> id AND revoked_at IS NOT NULL)),
    CONSTRAINT sessions_user_agent_length CHECK (octet_length(user_agent) <= 1024)
);

CREATE INDEX sessions_user_created_idx ON sessions (user_id, created_at);
CREATE INDEX sessions_last_used_idx ON sessions (last_used_at);
CREATE INDEX sessions_expires_idx ON sessions (expires_at);

CREATE INDEX sessions_family_id_idx ON sessions (family_id);

CREATE INDEX login_tokens_user_pending_idx
    ON login_tokens (user_id)
    WHERE consumed_at IS NULL AND invalidated_at IS NULL;

CREATE TABLE user_terms_acceptances (
    user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    terms_version_id TEXT NOT NULL REFERENCES terms_versions(id),
    accepted_at TIMESTAMPTZ NOT NULL,
    PRIMARY KEY (user_id, terms_version_id)
);

CREATE INDEX user_terms_acceptances_terms_idx
    ON user_terms_acceptances (terms_version_id);
