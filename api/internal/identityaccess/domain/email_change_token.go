package domain

import (
	"strings"
	"time"
)

type EmailChangeToken struct {
	id            string
	userID        string
	newEmail      Email
	expiresAt     *time.Time
	consumedAt    *time.Time
	invalidatedAt *time.Time
}

func NewEmailChangeToken(id, userID string, newEmail Email, expiresAt, now time.Time) (*EmailChangeToken, error) {
	if !expiresAt.After(now) {
		return nil, ErrInvalidEmailChangeTokenExpiresAt
	}
	token := &EmailChangeToken{
		id:        id,
		userID:    userID,
		newEmail:  newEmail,
		expiresAt: cloneTime(&expiresAt),
	}
	if err := validateEmailChangeToken(token); err != nil {
		return nil, err
	}
	return token, nil
}

func RehydrateEmailChangeToken(id, userID, newEmailRaw string, expiresAt time.Time, consumedAt, invalidatedAt *time.Time) (*EmailChangeToken, error) {
	email, err := ParseEmail(newEmailRaw)
	if err != nil {
		return nil, err
	}
	token := &EmailChangeToken{
		id:            id,
		userID:        userID,
		newEmail:      email,
		expiresAt:     cloneTime(&expiresAt),
		consumedAt:    cloneTime(consumedAt),
		invalidatedAt: cloneTime(invalidatedAt),
	}
	if err := validateEmailChangeToken(token); err != nil {
		return nil, err
	}
	return token, nil
}

func validateEmailChangeToken(t *EmailChangeToken) error {
	if strings.TrimSpace(t.id) == "" {
		return ErrInvalidEmailChangeTokenID
	}
	if strings.TrimSpace(t.userID) == "" {
		return ErrInvalidEmailChangeTokenUserID
	}
	if t.newEmail.String() == "" {
		return ErrInvalidEmail
	}
	if t.expiresAt == nil || t.expiresAt.IsZero() {
		return ErrInvalidEmailChangeTokenExpiresAt
	}
	if t.consumedAt != nil && t.consumedAt.IsZero() {
		return ErrInvalidEmailChangeTokenConsumedAt
	}
	if t.invalidatedAt != nil && t.invalidatedAt.IsZero() {
		return ErrInvalidEmailChangeTokenInvalidatedAt
	}
	if t.consumedAt != nil && t.invalidatedAt != nil {
		return ErrInvalidEmailChangeTokenState
	}
	return nil
}

func (t *EmailChangeToken) ID() string          { return t.id }
func (t *EmailChangeToken) UserID() string      { return t.userID }
func (t *EmailChangeToken) NewEmail() Email     { return t.newEmail }
func (t *EmailChangeToken) ExpiresAt() time.Time { return *t.expiresAt }

func (t *EmailChangeToken) ConsumedAt() (time.Time, bool) {
	if t.consumedAt == nil {
		return time.Time{}, false
	}
	return *t.consumedAt, true
}

func (t *EmailChangeToken) InvalidatedAt() (time.Time, bool) {
	if t.invalidatedAt == nil {
		return time.Time{}, false
	}
	return *t.invalidatedAt, true
}

func (t *EmailChangeToken) IsConsumed() bool             { return t.consumedAt != nil }
func (t *EmailChangeToken) IsInvalidated() bool          { return t.invalidatedAt != nil }
func (t *EmailChangeToken) IsExpired(now time.Time) bool { return t.expiresAt == nil || !t.expiresAt.After(now) }

func (t *EmailChangeToken) Consume(now time.Time) error {
	now = now.UTC()
	if t.IsConsumed() {
		return ErrEmailChangeTokenAlreadyConsumed
	}
	if t.IsInvalidated() {
		return ErrEmailChangeTokenInvalidated
	}
	if t.IsExpired(now) {
		return ErrEmailChangeTokenExpired
	}
	t.consumedAt = &now
	return nil
}

func (t *EmailChangeToken) Invalidate(now time.Time) error {
	if now.IsZero() {
		return ErrInvalidEmailChangeTokenInvalidatedAt
	}
	if t.IsConsumed() {
		return ErrEmailChangeTokenAlreadyConsumed
	}
	if t.invalidatedAt == nil {
		t.invalidatedAt = cloneTime(&now)
	}
	return nil
}
