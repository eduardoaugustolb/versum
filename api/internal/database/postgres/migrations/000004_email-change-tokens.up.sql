CREATE TABLE email_change_tokens (
    id TEXT PRIMARY KEY,
    token_hash BYTEA NOT NULL UNIQUE,
    user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    new_email_ciphertext BYTEA NOT NULL,
    new_email_lookup_hmac BYTEA NOT NULL,
    new_email_encryption_key_version SMALLINT NOT NULL CHECK (new_email_encryption_key_version > 0),
    new_email_lookup_key_version SMALLINT NOT NULL CHECK (new_email_lookup_key_version > 0),
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    expires_at TIMESTAMPTZ NOT NULL CHECK (expires_at > created_at),
    consumed_at TIMESTAMPTZ,
    invalidated_at TIMESTAMPTZ,
    CONSTRAINT email_change_tokens_terminal_state CHECK (
        NOT (consumed_at IS NOT NULL AND invalidated_at IS NOT NULL)
    )
);

CREATE INDEX email_change_tokens_user_pending_idx
    ON email_change_tokens (user_id)
    WHERE consumed_at IS NULL AND invalidated_at IS NULL;

CREATE INDEX email_change_tokens_expires_idx
    ON email_change_tokens (expires_at);
