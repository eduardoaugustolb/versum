package application

import (
	"context"
	"time"
)

type MaintenanceRepository interface {
	ScrubExpiredPendingPayloads(ctx context.Context, createdBefore, now time.Time, limit int) (int64, error)
	PurgeTerminalEvents(ctx context.Context, terminalBefore time.Time, limit int) (int64, error)
	ReencryptPendingPayloadsBatch(ctx context.Context, targetKeyVersion int, limit int) (int64, error)
	CountPendingPayloadsWithOtherKeyVersion(ctx context.Context, currentKeyVersion int) (int64, error)
}
