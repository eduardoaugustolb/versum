DROP TABLE IF EXISTS user_terms_acceptances;

DROP INDEX IF EXISTS login_tokens_user_pending_idx;

ALTER TABLE login_tokens
    DROP CONSTRAINT IF EXISTS login_tokens_terminal_state,
    DROP COLUMN IF EXISTS invalidated_at,
    DROP COLUMN IF EXISTS terms_version_id;

DROP TABLE IF EXISTS terms_versions;

DROP INDEX IF EXISTS users_unconfirmed_created_idx;

ALTER TABLE users
    DROP COLUMN IF EXISTS confirmed_at;
