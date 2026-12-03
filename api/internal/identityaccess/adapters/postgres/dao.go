package postgres

import (
	"context"
	"time"

	dbexec "github.com/eduardoaugustolb/versum/api/internal/database"
	ports "github.com/eduardoaugustolb/versum/api/internal/identityaccess/application"
)

type UserRecord struct {
	ID          string
	Email       ports.ProtectedEmail
	ConfirmedAt *time.Time
}
type LoginTokenRecord struct {
	ID, UserID, TermsVersionID string
	ExpiresAt                  time.Time
	ConsumedAt, InvalidatedAt  *time.Time
}
type EmailChangeTokenRecord struct {
	ID, UserID                string
	NewEmail                  ports.ProtectedEmail
	ExpiresAt                 time.Time
	ConsumedAt, InvalidatedAt *time.Time
}
type TermsVersionRecord struct {
	ID, Version, Title, Content string
	ContentSHA256               []byte
	PublishedAt                 time.Time
	Active                      bool
}
type TermsAcceptanceRecord struct {
	UserID, TermsVersionID string
	AcceptedAt             time.Time
}
type SessionRecord struct {
	ID, UserID, FamilyID, IPAddress, UserAgent string
	RevokedAt, LastUsedAt                      *time.Time
	ExpiresAt                                  time.Time
	Replacement                                *string
}
type DAO struct{ db dbexec.Executor }

func NewDAO(db dbexec.Executor) *DAO { return &DAO{db: db} }

func scanUserRecord(row dbexec.Row) (UserRecord, error) {
	var v UserRecord
	err := row.Scan(&v.ID, &v.Email.Ciphertext, &v.Email.LookupHMAC, &v.Email.EncryptionKeyVersion, &v.Email.LookupKeyVersion, &v.ConfirmedAt)
	return v, err
}

func scanLoginTokenRecord(row dbexec.Row) (LoginTokenRecord, error) {
	var v LoginTokenRecord
	err := row.Scan(&v.ID, &v.UserID, &v.TermsVersionID, &v.ExpiresAt, &v.ConsumedAt, &v.InvalidatedAt)
	return v, err
}

func scanEmailChangeTokenRecord(row dbexec.Row) (EmailChangeTokenRecord, error) {
	var v EmailChangeTokenRecord
	err := row.Scan(&v.ID, &v.UserID, &v.NewEmail.Ciphertext, &v.NewEmail.LookupHMAC, &v.NewEmail.EncryptionKeyVersion, &v.NewEmail.LookupKeyVersion, &v.ExpiresAt, &v.ConsumedAt, &v.InvalidatedAt)
	return v, err
}

func scanTermsVersionRecord(row dbexec.Row) (TermsVersionRecord, error) {
	var v TermsVersionRecord
	err := row.Scan(&v.ID, &v.Version, &v.Title, &v.Content, &v.ContentSHA256, &v.PublishedAt, &v.Active)
	return v, err
}

func scanTermsAcceptanceRecord(row dbexec.Row) (TermsAcceptanceRecord, error) {
	var v TermsAcceptanceRecord
	err := row.Scan(&v.UserID, &v.TermsVersionID, &v.AcceptedAt)
	return v, err
}

func scanSessionRecord(row dbexec.Row) (SessionRecord, error) {
	var v SessionRecord
	err := row.Scan(&v.ID, &v.UserID, &v.RevokedAt, &v.LastUsedAt, &v.ExpiresAt, &v.FamilyID, &v.IPAddress, &v.UserAgent, &v.Replacement)
	return v, err
}

func (d *DAO) InsertUser(ctx context.Context, id string, email ports.ProtectedEmail) error {
	var returnedID string
	return d.db.QueryRow(ctx, CreateUserQuery, id, email.Ciphertext, email.LookupHMAC, email.EncryptionKeyVersion, email.LookupKeyVersion).Scan(&returnedID)
}

func (d *DAO) UserByID(ctx context.Context, id string) (UserRecord, error) {
	return scanUserRecord(d.db.QueryRow(ctx, FindUserByIDQuery, id))
}

func (d *DAO) UserByLookupCandidates(ctx context.Context, hashes [][]byte, versions []int16) (UserRecord, error) {
	return scanUserRecord(d.db.QueryRow(ctx, FindUserByLookupCandidatesQuery, hashes, versions))
}

func (d *DAO) UpdateUserLookup(ctx context.Context, id string, hash []byte, version, previousVersion int) error {
	return d.db.Exec(ctx, UpdateUserLookupKeyQuery, id, hash, version, previousVersion)
}

func (d *DAO) ConfirmUser(ctx context.Context, id string, confirmedAt time.Time) error {
	var returnedID string
	return d.db.QueryRow(ctx, ConfirmUserQuery, id, confirmedAt).Scan(&returnedID)
}

func (d *DAO) UpdateUserEmail(ctx context.Context, id string, email ports.ProtectedEmail, updatedAt time.Time) error {
	var returnedID string
	return d.db.QueryRow(ctx, UpdateUserEmailQuery, id, email.Ciphertext, email.LookupHMAC, email.EncryptionKeyVersion, email.LookupKeyVersion, updatedAt).Scan(&returnedID)
}

func (d *DAO) UsersForReencryption(ctx context.Context, targetEncryptionKeyVersion, limit int) ([]UserRecord, error) {
	rows, err := d.db.Query(ctx, FindUsersForReencryptionQuery, targetEncryptionKeyVersion, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	records := []UserRecord{}
	for rows.Next() {
		record, err := scanUserRecord(rows)
		if err != nil {
			return nil, err
		}
		records = append(records, record)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return records, nil
}

func (d *DAO) UpdateUserReencryptedEmail(ctx context.Context, id string, email ports.ProtectedEmail, updatedAt time.Time, previousEncryptionKeyVersion int) error {
	return d.db.Exec(ctx, UpdateUserReencryptedEmailQuery, id, email.Ciphertext, email.LookupHMAC, email.EncryptionKeyVersion, email.LookupKeyVersion, updatedAt, previousEncryptionKeyVersion)
}

func (d *DAO) CountUsersWithOtherEncryptionKeyVersion(ctx context.Context, currentVersion int) (int64, error) {
	var count int64
	err := d.db.QueryRow(ctx, CountUsersWithOtherEncryptionKeyVersionQuery, currentVersion).Scan(&count)
	return count, err
}

func (d *DAO) PurgeAbandonedUnconfirmedUsers(ctx context.Context, createdBefore, now time.Time, limit int) (int64, error) {
	var deleted int64
	err := d.db.QueryRow(ctx, PurgeAbandonedUnconfirmedUsersQuery, createdBefore, now, limit).Scan(&deleted)
	return deleted, err
}

func (d *DAO) DeleteUser(ctx context.Context, id string) error {
	return d.db.Exec(ctx, DeleteUserQuery, id)
}

func (d *DAO) InsertLoginToken(ctx context.Context, id string, hash []byte, userID, termsVersionID string, expiresAt time.Time, consumedAt, invalidatedAt any) error {
	return d.db.Exec(ctx, CreateLoginTokenQuery, id, hash, userID, termsVersionID, expiresAt, consumedAt, invalidatedAt)
}

func (d *DAO) LoginTokenByID(ctx context.Context, id string) (LoginTokenRecord, error) {
	return scanLoginTokenRecord(d.db.QueryRow(ctx, FindLoginTokenByIDQuery, id))
}

func (d *DAO) LoginTokenByHash(ctx context.Context, hash []byte) (LoginTokenRecord, error) {
	return scanLoginTokenRecord(d.db.QueryRow(ctx, FindLoginTokenByTokenHashQuery, hash))
}

func (d *DAO) ConsumeLoginToken(ctx context.Context, id string, at time.Time) error {
	var returnedID string
	return d.db.QueryRow(ctx, ConsumeLoginTokenByIDQuery, id, at).Scan(&returnedID)
}

func (d *DAO) InvalidatePendingLoginTokensByUserID(ctx context.Context, userID string, at time.Time) error {
	return d.db.Exec(ctx, InvalidatePendingLoginTokensByUserIDQuery, userID, at)
}

func (d *DAO) PurgeTerminalLoginTokens(ctx context.Context, terminalBefore time.Time, limit int) (int64, error) {
	var deleted int64
	err := d.db.QueryRow(ctx, PurgeTerminalLoginTokensQuery, terminalBefore, limit).Scan(&deleted)
	return deleted, err
}

func (d *DAO) InsertEmailChangeToken(ctx context.Context, id string, hash []byte, userID string, newEmail ports.ProtectedEmail, expiresAt time.Time, consumedAt, invalidatedAt any) error {
	return d.db.Exec(ctx, CreateEmailChangeTokenQuery, id, hash, userID, newEmail.Ciphertext, newEmail.LookupHMAC, newEmail.EncryptionKeyVersion, newEmail.LookupKeyVersion, expiresAt, consumedAt, invalidatedAt)
}

func (d *DAO) EmailChangeTokenByID(ctx context.Context, id string) (EmailChangeTokenRecord, error) {
	return scanEmailChangeTokenRecord(d.db.QueryRow(ctx, FindEmailChangeTokenByIDQuery, id))
}

func (d *DAO) EmailChangeTokenByHash(ctx context.Context, hash []byte) (EmailChangeTokenRecord, error) {
	return scanEmailChangeTokenRecord(d.db.QueryRow(ctx, FindEmailChangeTokenByHashQuery, hash))
}

func (d *DAO) ConsumeEmailChangeToken(ctx context.Context, id string, at time.Time) error {
	var returnedID string
	return d.db.QueryRow(ctx, ConsumeEmailChangeTokenByIDQuery, id, at).Scan(&returnedID)
}

func (d *DAO) InvalidatePendingEmailChangeTokensByUserID(ctx context.Context, userID string, at time.Time) error {
	return d.db.Exec(ctx, InvalidatePendingEmailChangeTokensByUserIDQuery, userID, at)
}

func (d *DAO) PurgeTerminalEmailChangeTokens(ctx context.Context, terminalBefore time.Time, limit int) (int64, error) {
	var deleted int64
	err := d.db.QueryRow(ctx, PurgeTerminalEmailChangeTokensQuery, terminalBefore, limit).Scan(&deleted)
	return deleted, err
}

func (d *DAO) InsertTermsVersion(ctx context.Context, id, version, title, content string, contentSHA256 []byte, publishedAt time.Time, active bool) error {
	return d.db.Exec(ctx, CreateTermsVersionQuery, id, version, title, content, contentSHA256, publishedAt, active)
}

func (d *DAO) TermsVersionByID(ctx context.Context, id string) (TermsVersionRecord, error) {
	return scanTermsVersionRecord(d.db.QueryRow(ctx, FindTermsVersionByIDQuery, id))
}

func (d *DAO) InsertTermsAcceptance(ctx context.Context, userID, termsVersionID string, acceptedAt time.Time) error {
	return d.db.Exec(ctx, RecordTermsAcceptanceQuery, userID, termsVersionID, acceptedAt)
}

func (d *DAO) TermsAcceptancesByUserID(ctx context.Context, userID string) ([]TermsAcceptanceRecord, error) {
	rows, err := d.db.Query(ctx, ListTermsAcceptancesByUserIDQuery, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	records := []TermsAcceptanceRecord{}
	for rows.Next() {
		record, err := scanTermsAcceptanceRecord(rows)
		if err != nil {
			return nil, err
		}
		records = append(records, record)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return records, nil
}

func (d *DAO) InsertSession(ctx context.Context, id string, hash []byte, userID string, revokedAt, lastUsedAt any, expiresAt time.Time, familyID, ip, ua string) error {
	return d.db.Exec(ctx, CreateSessionQuery, id, hash, userID, revokedAt, lastUsedAt, expiresAt, familyID, ip, ua)
}

func (d *DAO) SessionByID(ctx context.Context, id string) (SessionRecord, error) {
	return scanSessionRecord(d.db.QueryRow(ctx, FindSessionByIDQuery, id))
}

func (d *DAO) SessionByHash(ctx context.Context, hash []byte) (SessionRecord, error) {
	return scanSessionRecord(d.db.QueryRow(ctx, FindSessionBySecretHashQuery, hash))
}

func (d *DAO) RevokeSession(ctx context.Context, id string, at time.Time) error {
	return d.db.Exec(ctx, RevokeSessionQuery, id, at)
}

func (d *DAO) RevokeAllSessions(ctx context.Context, userID string, at time.Time) error {
	return d.db.Exec(ctx, RevokeAllSessionsQuery, userID, at)
}

func (d *DAO) PurgeTerminalSessions(ctx context.Context, terminalBefore time.Time, limit int) (int64, error) {
	var deleted int64
	err := d.db.QueryRow(ctx, PurgeTerminalSessionsQuery, terminalBefore, limit).Scan(&deleted)
	return deleted, err
}

func (d *DAO) LockUser(ctx context.Context, userID string) error {
	var returnedID string
	return d.db.QueryRow(ctx, LockSessionsByUserIDQuery, userID).Scan(&returnedID)
}

func (d *DAO) RotateSession(ctx context.Context, id string, revokedAt, lastUsedAt time.Time, replacement string) error {
	var returnedID string
	return d.db.QueryRow(ctx, SaveSessionRotationQuery, id, revokedAt, lastUsedAt, replacement).Scan(&returnedID)
}

func (d *DAO) RevokeSessionFamily(ctx context.Context, userID, familyID string, at time.Time) error {
	return d.db.Exec(ctx, RevokeSessionFamilyQuery, userID, familyID, at)
}

func (d *DAO) UpdateSessionUsage(ctx context.Context, id string, at time.Time) error {
	var returnedID string
	return d.db.QueryRow(ctx, SaveSessionUsageQuery, id, at).Scan(&returnedID)
}

func (d *DAO) SessionsByUserID(ctx context.Context, userID string) ([]SessionRecord, error) {
	rows, err := d.db.Query(ctx, ListSessionsByUserIDQuery, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	records := []SessionRecord{}
	for rows.Next() {
		record, err := scanSessionRecord(rows)
		if err != nil {
			return nil, err
		}
		records = append(records, record)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return records, nil
}
