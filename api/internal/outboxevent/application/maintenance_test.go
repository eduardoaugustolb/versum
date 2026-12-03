package application_test

import (
	"context"
	"testing"
	"time"

	"github.com/eduardoaugustolb/versum/api/internal/outboxevent/application"
)

type fakeMaintenanceRepo struct {
	scrubbed, purged, reencrypted, remaining int64
}

func (f *fakeMaintenanceRepo) ScrubExpiredPendingPayloads(context.Context, time.Time, time.Time, int) (int64, error) {
	return f.scrubbed, nil
}
func (f *fakeMaintenanceRepo) PurgeTerminalEvents(context.Context, time.Time, int) (int64, error) {
	return f.purged, nil
}
func (f *fakeMaintenanceRepo) ReencryptPendingPayloadsBatch(context.Context, int, int) (int64, error) {
	return f.reencrypted, nil
}
func (f *fakeMaintenanceRepo) CountPendingPayloadsWithOtherKeyVersion(context.Context, int) (int64, error) {
	return f.remaining, nil
}

type staticClock struct{ now time.Time }

func (c staticClock) Now() time.Time { return c.now }

func TestOutboxMaintenanceCommands(t *testing.T) {
	repo := &fakeMaintenanceRepo{scrubbed: 2, purged: 4, reencrypted: 3, remaining: 0}
	purgeUC, err := application.NewPurgeAndScrubOutbox(repo, staticClock{now: time.Now().UTC()}, application.DefaultOutboxRetentionPolicy)
	if err != nil {
		t.Fatal(err)
	}
	res, err := purgeUC.Execute(t.Context())
	if err != nil || res.ScrubbedExpired != 2 || res.PurgedTerminal != 4 {
		t.Fatalf("unexpected purge result: %+v, %v", res, err)
	}

	reencUC, err := application.NewReencryptOutboxPayloads(repo, 2, 50)
	if err != nil {
		t.Fatal(err)
	}
	updated, err := reencUC.ExecuteBatch(t.Context())
	if err != nil || updated != 3 {
		t.Fatalf("unexpected reencrypt result: %d, %v", updated, err)
	}
	rem, err := reencUC.RemainingOldKeyCount(t.Context())
	if err != nil || rem != 0 {
		t.Fatalf("unexpected remaining count: %d, %v", rem, err)
	}
}
