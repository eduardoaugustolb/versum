package postgres

import (
	"context"
	"fmt"
	"time"

	dbexec "github.com/eduardoaugustolb/versum/api/internal/database"
	"github.com/eduardoaugustolb/versum/api/internal/outboxevent/application"
)

const (
	scrubExpiredPendingPayloadsQuery = `
		WITH candidates AS (
			SELECT id
			FROM outbox_events
			WHERE processed_at IS NULL
			  AND failed_at IS NULL
			  AND created_at <= $1
			  AND (leased_until IS NULL OR leased_until <= $2)
			ORDER BY created_at ASC, id ASC
			LIMIT $3
			FOR UPDATE SKIP LOCKED
		),
		scrubbed AS (
			UPDATE outbox_events
			SET failed_at = $2,
			    lease_token = NULL,
			    leased_until = NULL,
			    payload_ciphertext = ''::bytea,
			    last_error_redacted = 'expired_before_delivery'
			WHERE id IN (SELECT id FROM candidates)
			RETURNING id
		)
		SELECT count(*) FROM scrubbed
	`
	purgeTerminalOutboxEventsQuery = `
		WITH candidates AS (
			SELECT id
			FROM outbox_events
			WHERE (processed_at IS NOT NULL AND processed_at <= $1)
			   OR (failed_at IS NOT NULL AND failed_at <= $1)
			ORDER BY created_at ASC, id ASC
			LIMIT $2
			FOR UPDATE SKIP LOCKED
		),
		deleted AS (
			DELETE FROM outbox_events
			WHERE id IN (SELECT id FROM candidates)
			RETURNING id
		)
		SELECT count(*) FROM deleted
	`
	selectOutboxForReencryptionQuery = `
		SELECT id, payload_ciphertext, payload_key_version
		FROM outbox_events
		WHERE processed_at IS NULL
		  AND failed_at IS NULL
		  AND octet_length(payload_ciphertext) > 0
		  AND payload_key_version <> $1
		  AND (leased_until IS NULL OR leased_until <= CURRENT_TIMESTAMP)
		ORDER BY created_at ASC, id ASC
		LIMIT $2
		FOR UPDATE SKIP LOCKED
	`
	updateReencryptedOutboxPayloadQuery = `
		UPDATE outbox_events
		SET payload_ciphertext = $2,
		    payload_key_version = $3
		WHERE id = $1 AND payload_key_version = $4
	`
	countPendingOutboxOtherKeyVersionQuery = `
		SELECT count(*)
		FROM outbox_events
		WHERE processed_at IS NULL
		  AND failed_at IS NULL
		  AND octet_length(payload_ciphertext) > 0
		  AND payload_key_version <> $1
	`
)

type MaintenanceRepository struct {
	db               dbexec.Executor
	payloadProtector application.PayloadProtector
}

var _ application.MaintenanceRepository = (*MaintenanceRepository)(nil)

func NewMaintenanceRepository(db dbexec.Executor, protector application.PayloadProtector) *MaintenanceRepository {
	return &MaintenanceRepository{db: db, payloadProtector: protector}
}

func (r *MaintenanceRepository) ScrubExpiredPendingPayloads(ctx context.Context, createdBefore, now time.Time, limit int) (int64, error) {
	var count int64
	if err := r.db.QueryRow(ctx, scrubExpiredPendingPayloadsQuery, createdBefore.UTC(), now.UTC(), limit).Scan(&count); err != nil {
		return 0, fmt.Errorf("scrubbing expired outbox payloads: %w", err)
	}
	return count, nil
}

func (r *MaintenanceRepository) PurgeTerminalEvents(ctx context.Context, terminalBefore time.Time, limit int) (int64, error) {
	var count int64
	if err := r.db.QueryRow(ctx, purgeTerminalOutboxEventsQuery, terminalBefore.UTC(), limit).Scan(&count); err != nil {
		return 0, fmt.Errorf("purging terminal outbox events: %w", err)
	}
	return count, nil
}

func (r *MaintenanceRepository) ReencryptPendingPayloadsBatch(ctx context.Context, targetKeyVersion, limit int) (int64, error) {
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return 0, fmt.Errorf("starting outbox reencryption tx: %w", err)
	}
	defer tx.Rollback(ctx)

	rows, err := tx.Query(ctx, selectOutboxForReencryptionQuery, targetKeyVersion, limit)
	if err != nil {
		return 0, fmt.Errorf("selecting outbox payloads for reencryption: %w", err)
	}
	type item struct {
		id         string
		protected  application.ProtectedPayload
	}
	var batch []item
	for rows.Next() {
		var it item
		if err := rows.Scan(&it.id, &it.protected.Ciphertext, &it.protected.KeyVersion); err != nil {
			rows.Close()
			return 0, fmt.Errorf("scanning outbox payload for reencryption: %w", err)
		}
		batch = append(batch, it)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return 0, fmt.Errorf("iterating outbox payloads for reencryption: %w", err)
	}
	rows.Close()

	var updated int64
	for _, it := range batch {
		raw, err := r.payloadProtector.Unprotect(ctx, it.protected)
		if err != nil {
			return 0, fmt.Errorf("unprotecting outbox payload: %w", err)
		}
		next, err := r.payloadProtector.Protect(ctx, raw)
		if err != nil {
			return 0, fmt.Errorf("reencrypting outbox payload: %w", err)
		}
		if next.KeyVersion != targetKeyVersion {
			return 0, fmt.Errorf("current protector payload key version is %d, want %d", next.KeyVersion, targetKeyVersion)
		}
		if err := tx.Exec(ctx, updateReencryptedOutboxPayloadQuery, it.id, next.Ciphertext, next.KeyVersion, it.protected.KeyVersion); err != nil {
			return 0, fmt.Errorf("updating reencrypted outbox payload: %w", err)
		}
		updated++
	}
	if err := tx.Commit(ctx); err != nil {
		return 0, fmt.Errorf("committing outbox reencryption tx: %w", err)
	}
	return updated, nil
}

func (r *MaintenanceRepository) CountPendingPayloadsWithOtherKeyVersion(ctx context.Context, currentKeyVersion int) (int64, error) {
	var count int64
	if err := r.db.QueryRow(ctx, countPendingOutboxOtherKeyVersionQuery, currentKeyVersion).Scan(&count); err != nil {
		return 0, fmt.Errorf("counting outbox payloads with old key: %w", err)
	}
	return count, nil
}
