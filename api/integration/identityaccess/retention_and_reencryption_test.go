package identityaccess_test

import (
	"bytes"
	"testing"
	"time"

	"github.com/eduardoaugustolb/versum/api/integration/testdb"
	"github.com/eduardoaugustolb/versum/api/internal/config"
	"github.com/eduardoaugustolb/versum/api/internal/cryptography/keyring"
	"github.com/eduardoaugustolb/versum/api/internal/database/postgres"
	"github.com/eduardoaugustolb/versum/api/internal/id"
	identitycrypto "github.com/eduardoaugustolb/versum/api/internal/identityaccess/adapters/cryptography"
	identitypg "github.com/eduardoaugustolb/versum/api/internal/identityaccess/adapters/postgres"
	"github.com/eduardoaugustolb/versum/api/internal/identityaccess/application/commands"
	"github.com/eduardoaugustolb/versum/api/internal/identityaccess/domain"
)

type staticClock struct{ now time.Time }

func (c staticClock) Now() time.Time { return c.now }

func TestPurgeIdentityRetentionCutoffsChainsAndIdempotency(t *testing.T) {
	ctx := t.Context()
	pool := testdb.New(t)
	db := postgres.NewPgxExecutor(pool)
	dao := identitypg.NewDAO(db)
	users := identitypg.NewUserRepository(dao, testEmailProtector{})
	tokens := identitypg.NewLoginTokenRepository(dao)
	ecTokens := identitypg.NewEmailChangeTokenRepository(dao, testEmailProtector{})
	sessions := identitypg.NewSessionRepository(dao)
	createTestTermsVersion(ctx, t, db, "terms-v1", "v1", true)

	base := time.Now().UTC().Truncate(time.Microsecond)
	oldTime := base.Add(-48 * time.Hour)
	recentTime := base.Add(-2 * time.Hour)

	activeUser := createTestUser(ctx, t, db, "active-user", "active@example.com")
	if err := users.ConfirmUser(ctx, activeUser.ID(), oldTime); err != nil {
		t.Fatal(err)
	}
	abandonedUser := createTestUser(ctx, t, db, "abandoned-user", "abandoned@example.com")
	_ = db.Exec(ctx, "UPDATE users SET created_at = $2 WHERE id = $1", abandonedUser.ID(), oldTime)

	// Old expired login token vs fresh active login token.
	oldTok, _ := domain.NewLoginToken("lt-old", activeUser.ID(), "terms-v1", base.Add(time.Hour), base)
	_ = tokens.Create(ctx, oldTok, "lt-old-sec")
	_ = db.Exec(ctx, "UPDATE login_tokens SET created_at = $2, expires_at = $3 WHERE id = $1", oldTok.ID(), oldTime, oldTime.Add(time.Minute))
	freshTok, _ := domain.NewLoginToken("lt-fresh", activeUser.ID(), "terms-v1", base.Add(time.Hour), base)
	_ = tokens.Create(ctx, freshTok, "lt-fresh-sec")

	// Old consumed email change token vs recent one.
	newEmail, _ := domain.ParseEmail("new@example.com")
	oldEC, _ := domain.NewEmailChangeToken("ec-old", activeUser.ID(), newEmail, base.Add(time.Hour), base)
	_ = oldEC.Consume(base)
	_ = ecTokens.Create(ctx, oldEC, "ec-old-sec")
	_ = db.Exec(ctx, "UPDATE email_change_tokens SET consumed_at = $2 WHERE id = $1", oldEC.ID(), oldTime)

	// Rotated session chain (s1 -> s2) both revoked long ago, plus an active session s3.
	s1, _ := domain.NewSession("s1", activeUser.ID(), "fam-old", "", "", base.Add(24*time.Hour), base)
	s2, _ := domain.NewSession("s2", activeUser.ID(), "fam-old", "", "", base.Add(24*time.Hour), base)
	if err := sessions.CreateSession(ctx, s1, "sec-1"); err != nil {
		t.Fatal(err)
	}
	if err := sessions.CreateSession(ctx, s2, "sec-2"); err != nil {
		t.Fatal(err)
	}
	if err := s1.ReplaceWith(s2, base); err != nil {
		t.Fatal(err)
	}
	if err := sessions.SaveRotation(ctx, s1); err != nil {
		t.Fatal(err)
	}
	if err := sessions.RevokeSessionFamily(ctx, activeUser.ID(), "fam-old", base); err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(ctx, "UPDATE sessions SET revoked_at = $1 WHERE id IN ('s1','s2')", oldTime); err != nil {
		t.Fatal(err)
	}

	s3, _ := domain.NewSession("s3", activeUser.ID(), "fam-live", "", "", base.Add(24*time.Hour), recentTime)
	_ = sessions.CreateSession(ctx, s3, "sec-3")

	uow := identitypg.NewUnitOfWork(db, testEmailProtector{}, nil, id.UUIDGenerator{})
	pol := commands.RetentionPolicy{
		UnconfirmedUserTTL:          24 * time.Hour,
		LoginTokenTerminalTTL:       24 * time.Hour,
		EmailChangeTokenTerminalTTL: 24 * time.Hour,
		SessionTerminalTTL:          24 * time.Hour,
		BatchSize:                   1, // Exercise batch resumption across multiple passes!
	}
	uc, err := commands.NewPurgeIdentityRetention(uow, staticClock{now: base}, pol)
	if err != nil {
		t.Fatal(err)
	}

	// Pass 1 purges batch of 1 per table (including s2, leaving s1 for pass 2 due to FK!).
	res1, err := uc.Execute(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if res1.LoginTokens != 1 || res1.EmailChangeTokens != 1 || res1.Sessions != 1 || res1.UnconfirmedUsers != 1 {
		t.Fatalf("unexpected pass 1 counts: %+v", res1)
	}
	// Pass 2 purges s1 (now unreferenced) and nothing else.
	res2, err := uc.Execute(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if res2.Sessions != 1 || res2.LoginTokens != 0 || res2.EmailChangeTokens != 0 || res2.UnconfirmedUsers != 0 {
		t.Fatalf("unexpected pass 2 counts: %+v", res2)
	}
	// Pass 3 is a complete idempotent no-op.
	res3, err := uc.Execute(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if res3 != (commands.PurgeIdentityRetentionResult{}) {
		t.Fatalf("expected zero counts on idempotent repeat, got %+v", res3)
	}
	if _, err := sessions.FindSessionByID(ctx, s3.ID()); err != nil {
		t.Fatalf("active session s3 must be preserved: %v", err)
	}
	if _, err := tokens.FindByID(ctx, freshTok.ID()); err != nil {
		t.Fatalf("fresh token must be preserved: %v", err)
	}
}

func TestReencryptUserEmailsAllowsSafeOldKeyRemoval(t *testing.T) {
	ctx := t.Context()
	pool := testdb.New(t)
	db := postgres.NewPgxExecutor(pool)

	key1 := bytes.Repeat([]byte{1}, 32)
	key2 := bytes.Repeat([]byte{2}, 32)
	lookupKey := bytes.Repeat([]byte{3}, 32)

	krV1 := keyring.NewKeyRingStatic(config.Config{
		EncryptionKeyVersion: 1, EncryptionKey: key1, EncryptionKeys: map[int][]byte{1: key1},
		LookupKeyVersion: 1, LookupKey: lookupKey, LookupKeys: map[int][]byte{1: lookupKey},
	})
	repoV1 := identitypg.NewUserRepository(identitypg.NewDAO(db), identitycrypto.NewAESGCMEmailProtector(krV1))
	for _, idStr := range []string{"u1", "u2", "u3"} {
		u, _ := domain.NewUser(idStr, idStr+"@example.com")
		if err := repoV1.CreateUser(ctx, u); err != nil {
			t.Fatal(err)
		}
	}

	// Rotate to v2 keeping v1 in previous keys, re-encrypt in batches of 2.
	krV2WithPrev := keyring.NewKeyRingStatic(config.Config{
		EncryptionKeyVersion: 2, EncryptionKey: key2, EncryptionKeys: map[int][]byte{2: key2, 1: key1},
		LookupKeyVersion: 1, LookupKey: lookupKey, LookupKeys: map[int][]byte{1: lookupKey},
	})
	uowV2 := identitypg.NewUnitOfWork(db, identitycrypto.NewAESGCMEmailProtector(krV2WithPrev), nil, id.UUIDGenerator{})
	uc, err := commands.NewReencryptUserEmails(uowV2, staticClock{now: time.Now().UTC()}, 2, 2)
	if err != nil {
		t.Fatal(err)
	}
	if n, err := uc.ExecuteBatch(ctx); err != nil || n != 2 {
		t.Fatalf("batch 1: n=%d err=%v", n, err)
	}
	if n, err := uc.ExecuteBatch(ctx); err != nil || n != 1 {
		t.Fatalf("batch 2: n=%d err=%v", n, err)
	}
	if rem, err := uc.RemainingOldKeyCount(ctx); err != nil || rem != 0 {
		t.Fatalf("remaining old key count=%d err=%v", rem, err)
	}

	// Now remove key v1 completely and confirm every user still decrypts cleanly.
	krV2Only := keyring.NewKeyRingStatic(config.Config{
		EncryptionKeyVersion: 2, EncryptionKey: key2, EncryptionKeys: map[int][]byte{2: key2},
		LookupKeyVersion: 1, LookupKey: lookupKey, LookupKeys: map[int][]byte{1: lookupKey},
	})
	repoV2Only := identitypg.NewUserRepository(identitypg.NewDAO(db), identitycrypto.NewAESGCMEmailProtector(krV2Only))
	for _, idStr := range []string{"u1", "u2", "u3"} {
		u, err := repoV2Only.FindUserByID(ctx, idStr)
		if err != nil || u.Email().String() != idStr+"@example.com" {
			t.Fatalf("user %s unreadable after v1 key removal: %+v, err=%v", idStr, u, err)
		}
	}
}
