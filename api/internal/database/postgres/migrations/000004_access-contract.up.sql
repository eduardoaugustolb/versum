ALTER TABLE users
    ADD COLUMN confirmed_at TIMESTAMPTZ;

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

ALTER TABLE login_tokens
    ADD COLUMN terms_version_id TEXT NOT NULL REFERENCES terms_versions(id),
    ADD COLUMN invalidated_at TIMESTAMPTZ,
    ADD CONSTRAINT login_tokens_terminal_state CHECK (
        NOT (consumed_at IS NOT NULL AND invalidated_at IS NOT NULL)
    );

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
