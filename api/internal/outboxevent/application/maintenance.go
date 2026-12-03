package application

import (
	"context"
	"errors"
	"time"

	"github.com/eduardoaugustolb/versum/api/internal/clock"
)

type OutboxRetentionPolicy struct {
	PendingMaxAge      time.Duration
	TerminalRetention  time.Duration
	BatchSize          int
}

var DefaultOutboxRetentionPolicy = OutboxRetentionPolicy{
	PendingMaxAge:     24 * time.Hour,
	TerminalRetention: 7 * 24 * time.Hour,
	BatchSize:         100,
}

type OutboxMaintenanceResult struct {
	ScrubbedExpired int64
	PurgedTerminal  int64
}

type PurgeAndScrubOutbox struct {
	repo   MaintenanceRepository
	clock  clock.Clock
	policy OutboxRetentionPolicy
}

func NewPurgeAndScrubOutbox(repo MaintenanceRepository, clk clock.Clock, p OutboxRetentionPolicy) (*PurgeAndScrubOutbox, error) {
	if repo == nil || clk == nil {
		return nil, errors.New("repository and clock are required")
	}
	if p.PendingMaxAge <= 0 || p.TerminalRetention <= 0 || p.BatchSize <= 0 {
		return nil, errors.New("invalid outbox retention policy")
	}
	return &PurgeAndScrubOutbox{repo: repo, clock: clk, policy: p}, nil
}

func (uc *PurgeAndScrubOutbox) Execute(ctx context.Context) (OutboxMaintenanceResult, error) {
	now := uc.clock.Now().UTC()
	scrubbed, err := uc.repo.ScrubExpiredPendingPayloads(ctx, now.Add(-uc.policy.PendingMaxAge), now, uc.policy.BatchSize)
	if err != nil {
		return OutboxMaintenanceResult{}, err
	}
	purged, err := uc.repo.PurgeTerminalEvents(ctx, now.Add(-uc.policy.TerminalRetention), uc.policy.BatchSize)
	if err != nil {
		return OutboxMaintenanceResult{}, err
	}
	return OutboxMaintenanceResult{ScrubbedExpired: scrubbed, PurgedTerminal: purged}, nil
}

type ReencryptOutboxPayloads struct {
	repo             MaintenanceRepository
	targetKeyVersion int
	batchSize        int
}

func NewReencryptOutboxPayloads(repo MaintenanceRepository, targetKeyVersion, batchSize int) (*ReencryptOutboxPayloads, error) {
	if repo == nil || targetKeyVersion <= 0 || batchSize <= 0 {
		return nil, errors.New("invalid outbox reencryption configuration")
	}
	return &ReencryptOutboxPayloads{repo: repo, targetKeyVersion: targetKeyVersion, batchSize: batchSize}, nil
}

func (uc *ReencryptOutboxPayloads) ExecuteBatch(ctx context.Context) (int64, error) {
	return uc.repo.ReencryptPendingPayloadsBatch(ctx, uc.targetKeyVersion, uc.batchSize)
}

func (uc *ReencryptOutboxPayloads) RemainingOldKeyCount(ctx context.Context) (int64, error) {
	return uc.repo.CountPendingPayloadsWithOtherKeyVersion(ctx, uc.targetKeyVersion)
}
