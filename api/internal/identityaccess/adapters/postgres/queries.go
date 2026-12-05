package postgres

const (
	SaveSessionUsageQuery     = `UPDATE sessions SET last_used_at = $2 WHERE id = $1 AND revoked_at IS NULL AND replaced_by_session_id IS NULL AND expires_at > $2 AND (last_used_at IS NULL OR last_used_at <= $2) RETURNING id`
	LockSessionsByUserIDQuery = `SELECT id FROM users WHERE id = $1 FOR UPDATE`
	SaveSessionRotationQuery  = `UPDATE sessions SET revoked_at = $2, last_used_at = $3, replaced_by_session_id = $4 WHERE id = $1 AND revoked_at IS NULL AND replaced_by_session_id IS NULL AND expires_at > $2 RETURNING id`
	RevokeSessionFamilyQuery  = `UPDATE sessions SET revoked_at = $3 WHERE user_id = $1 AND family_id = $2 AND revoked_at IS NULL`

	FindUserByIDQuery = `SELECT id, email_ciphertext, email_lookup_hmac, email_encryption_key_version, email_lookup_key_version, confirmed_at FROM users WHERE id = $1`
	DeleteUserQuery   = `DELETE FROM users WHERE id = $1`
	ConfirmUserQuery  = `UPDATE users SET confirmed_at = COALESCE(confirmed_at, $2), updated_at = CASE WHEN confirmed_at IS NULL THEN $2 ELSE updated_at END WHERE id = $1 RETURNING id`
	UpdateUserEmailQuery = `UPDATE users SET email_ciphertext = $2, email_lookup_hmac = $3, email_encryption_key_version = $4, email_lookup_key_version = $5, updated_at = $6 WHERE id = $1 RETURNING id`
	FindUsersForReencryptionQuery = `
		SELECT id, email_ciphertext, email_lookup_hmac, email_encryption_key_version, email_lookup_key_version, confirmed_at
		FROM users
		WHERE email_encryption_key_version <> $1
		ORDER BY id ASC
		LIMIT $2
		FOR UPDATE SKIP LOCKED
	`
	UpdateUserReencryptedEmailQuery = `
		UPDATE users
		SET email_ciphertext = $2,
		    email_lookup_hmac = $3,
		    email_encryption_key_version = $4,
		    email_lookup_key_version = $5,
		    updated_at = $6
		WHERE id = $1 AND email_encryption_key_version = $7
	`
	CountUsersWithOtherEncryptionKeyVersionQuery = `SELECT count(*) FROM users WHERE email_encryption_key_version <> $1`
	PurgeAbandonedUnconfirmedUsersQuery = `
		WITH candidates AS (
			SELECT u.id
			FROM users AS u
			WHERE u.confirmed_at IS NULL
			  AND u.created_at <= $1
			  AND NOT EXISTS (
				  SELECT 1
				  FROM login_tokens AS lt
				  WHERE lt.user_id = u.id
					AND lt.consumed_at IS NULL
					AND lt.invalidated_at IS NULL
					AND lt.expires_at > $2
			  )
			ORDER BY u.created_at ASC, u.id ASC
			LIMIT $3
			FOR UPDATE SKIP LOCKED
		),
		deleted AS (
			DELETE FROM users
			WHERE id IN (SELECT id FROM candidates)
			RETURNING id
		)
		SELECT count(*) FROM deleted
	`
	FindUserByLookupCandidatesQuery = `
		WITH lookup_candidates AS (
			SELECT lookup_hmac, lookup_key_version, ordinality
			FROM unnest($1::bytea[], $2::smallint[]) WITH ORDINALITY
				AS candidates(lookup_hmac, lookup_key_version, ordinality)
		)
		SELECT u.id, u.email_ciphertext, u.email_lookup_hmac,
			u.email_encryption_key_version, u.email_lookup_key_version,
			u.confirmed_at
		FROM users AS u
		JOIN lookup_candidates AS c
			ON u.email_lookup_hmac = c.lookup_hmac
			AND u.email_lookup_key_version = c.lookup_key_version
		ORDER BY c.ordinality
		LIMIT 1
	`
	UpdateUserLookupKeyQuery = `UPDATE users SET email_lookup_hmac = $2, email_lookup_key_version = $3 WHERE id = $1 AND email_lookup_key_version = $4`
	CreateUserQuery          = `INSERT INTO users (id, email_ciphertext, email_lookup_hmac, email_encryption_key_version, email_lookup_key_version) VALUES ($1, $2, $3, $4, $5) ON CONFLICT DO NOTHING RETURNING id`

	CreateSessionQuery           = `INSERT INTO sessions (id, secret_hash, user_id, revoked_at, last_used_at, expires_at, family_id, ip_address, user_agent) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)`
	FindSessionByIDQuery         = `SELECT id, user_id, revoked_at, last_used_at, expires_at, family_id, ip_address, user_agent, replaced_by_session_id FROM sessions WHERE id = $1`
	FindSessionBySecretHashQuery = `SELECT id, user_id, revoked_at, last_used_at, expires_at, family_id, ip_address, user_agent, replaced_by_session_id FROM sessions WHERE secret_hash = $1`
	ListSessionsByUserIDQuery    = `SELECT id, user_id, revoked_at, last_used_at, expires_at, family_id, ip_address, user_agent, replaced_by_session_id FROM sessions WHERE user_id = $1 ORDER BY created_at ASC, id ASC`
	RevokeSessionQuery           = `UPDATE sessions SET revoked_at = $2 WHERE id = $1 AND revoked_at IS NULL`
	RevokeAllSessionsQuery       = `UPDATE sessions SET revoked_at = $2 WHERE user_id = $1 AND revoked_at IS NULL`
	PurgeTerminalSessionsQuery   = `
		WITH candidates AS (
			SELECT s.id
			FROM sessions AS s
			WHERE ((s.revoked_at IS NOT NULL AND s.revoked_at <= $1) OR s.expires_at <= $1)
			  AND NOT EXISTS (
				  SELECT 1
				  FROM sessions AS s2
				  WHERE s2.replaced_by_session_id = s.id
			  )
			ORDER BY s.id ASC
			LIMIT $2
			FOR UPDATE SKIP LOCKED
		),
		deleted AS (
			DELETE FROM sessions
			WHERE id IN (SELECT id FROM candidates)
			RETURNING id
		)
		SELECT count(*) FROM deleted
	`

	CreateLoginTokenQuery                     = `INSERT INTO login_tokens (id, token_hash, user_id, terms_version_id, expires_at, consumed_at, invalidated_at) VALUES ($1, $2, $3, $4, $5, $6, $7)`
	FindLoginTokenByIDQuery                   = `SELECT id, user_id, terms_version_id, expires_at, consumed_at, invalidated_at FROM login_tokens WHERE id = $1`
	FindLoginTokenByTokenHashQuery            = `SELECT id, user_id, terms_version_id, expires_at, consumed_at, invalidated_at FROM login_tokens WHERE token_hash = $1`
	ConsumeLoginTokenByIDQuery                = `UPDATE login_tokens SET consumed_at = $2 WHERE id = $1 AND consumed_at IS NULL AND invalidated_at IS NULL RETURNING id`
	InvalidatePendingLoginTokensByUserIDQuery = `UPDATE login_tokens SET invalidated_at = $2 WHERE user_id = $1 AND consumed_at IS NULL AND invalidated_at IS NULL`
	PurgeTerminalLoginTokensQuery             = `
		WITH candidates AS (
			SELECT id
			FROM login_tokens
			WHERE (consumed_at IS NOT NULL AND consumed_at <= $1)
			   OR (invalidated_at IS NOT NULL AND invalidated_at <= $1)
			   OR expires_at <= $1
			ORDER BY id ASC
			LIMIT $2
			FOR UPDATE SKIP LOCKED
		),
		deleted AS (
			DELETE FROM login_tokens
			WHERE id IN (SELECT id FROM candidates)
			RETURNING id
		)
		SELECT count(*) FROM deleted
	`

	CreateEmailChangeTokenQuery                    = `INSERT INTO email_change_tokens (id, token_hash, user_id, new_email_ciphertext, new_email_lookup_hmac, new_email_encryption_key_version, new_email_lookup_key_version, expires_at, consumed_at, invalidated_at) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)`
	FindEmailChangeTokenByIDQuery                  = `SELECT id, user_id, new_email_ciphertext, new_email_lookup_hmac, new_email_encryption_key_version, new_email_lookup_key_version, expires_at, consumed_at, invalidated_at FROM email_change_tokens WHERE id = $1`
	FindEmailChangeTokenByHashQuery                = `SELECT id, user_id, new_email_ciphertext, new_email_lookup_hmac, new_email_encryption_key_version, new_email_lookup_key_version, expires_at, consumed_at, invalidated_at FROM email_change_tokens WHERE token_hash = $1`
	ConsumeEmailChangeTokenByIDQuery               = `UPDATE email_change_tokens SET consumed_at = $2 WHERE id = $1 AND consumed_at IS NULL AND invalidated_at IS NULL RETURNING id`
	InvalidatePendingEmailChangeTokensByUserIDQuery = `UPDATE email_change_tokens SET invalidated_at = $2 WHERE user_id = $1 AND consumed_at IS NULL AND invalidated_at IS NULL`
	PurgeTerminalEmailChangeTokensQuery            = `
		WITH candidates AS (
			SELECT id
			FROM email_change_tokens
			WHERE (consumed_at IS NOT NULL AND consumed_at <= $1)
			   OR (invalidated_at IS NOT NULL AND invalidated_at <= $1)
			   OR expires_at <= $1
			ORDER BY id ASC
			LIMIT $2
			FOR UPDATE SKIP LOCKED
		),
		deleted AS (
			DELETE FROM email_change_tokens
			WHERE id IN (SELECT id FROM candidates)
			RETURNING id
		)
		SELECT count(*) FROM deleted
	`

	CreateTermsVersionQuery           = `INSERT INTO terms_versions (id, version, title, content, content_sha256, published_at, is_active) VALUES ($1, $2, $3, $4, $5, $6, $7)`
	FindTermsVersionByIDQuery         = `SELECT id, version, title, content, content_sha256, published_at, is_active FROM terms_versions WHERE id = $1`
	RecordTermsAcceptanceQuery        = `INSERT INTO user_terms_acceptances (user_id, terms_version_id, accepted_at) VALUES ($1, $2, $3) ON CONFLICT (user_id, terms_version_id) DO NOTHING`
	ListTermsAcceptancesByUserIDQuery = `SELECT user_id, terms_version_id, accepted_at FROM user_terms_acceptances WHERE user_id = $1 ORDER BY accepted_at ASC, terms_version_id ASC`
)
