package domain

import (
	"strings"
	"time"
)

type LoginToken struct {
	id             string
	userId         string
	termsVersionID string
	expiresAt      *time.Time
	consumedAt     *time.Time
	invalidatedAt  *time.Time
}

func NewLoginToken(id string, userId string, termsVersionID string, expiresAt time.Time, now time.Time) (*LoginToken, error) {
	if !expiresAt.After(now) {
		return nil, ErrInvalidLoginTokenExpiresAt
	}
	logintoken := &LoginToken{
		id:             id,
		userId:         userId,
		termsVersionID: termsVersionID,
		expiresAt:      cloneTime(&expiresAt),
	}

	if err := validateLoginToken(logintoken); err != nil {
		return nil, err
	}

	return logintoken, nil
}

func RehydrateLoginToken(id string, userId string, termsVersionID string, expiresAt time.Time, consumedAt, invalidatedAt *time.Time) (*LoginToken, error) {
	logintoken := &LoginToken{
		id:             id,
		userId:         userId,
		termsVersionID: termsVersionID,
		expiresAt:      cloneTime(&expiresAt),
		consumedAt:     cloneTime(consumedAt),
		invalidatedAt:  cloneTime(invalidatedAt),
	}

	if err := validateLoginToken(logintoken); err != nil {
		return nil, err
	}

	return logintoken, nil
}

func validateLoginToken(t *LoginToken) error {
	if strings.TrimSpace(t.id) == "" {
		return ErrInvalidLoginTokenID
	}

	if strings.TrimSpace(t.userId) == "" {
		return ErrInvalidLoginTokenUserID
	}

	if strings.TrimSpace(t.termsVersionID) == "" {
		return ErrInvalidTermsVersionID
	}

	if t.expiresAt == nil || t.expiresAt.IsZero() {
		return ErrInvalidLoginTokenExpiresAt
	}

	if t.consumedAt != nil && t.consumedAt.IsZero() {
		return ErrInvalidLoginTokenConsumedAt
	}

	if t.invalidatedAt != nil && t.invalidatedAt.IsZero() {
		return ErrInvalidLoginTokenInvalidatedAt
	}

	if t.consumedAt != nil && t.invalidatedAt != nil {
		return ErrInvalidLoginTokenState
	}

	return nil
}

func (t *LoginToken) ID() string {
	return t.id
}

func (t *LoginToken) UserID() string {
	return t.userId
}

func (t *LoginToken) TermsVersionID() string {
	return t.termsVersionID
}

func (t *LoginToken) ExpiresAt() time.Time {
	return *t.expiresAt
}

func (t *LoginToken) ConsumedAt() (time.Time, bool) {
	if t.consumedAt == nil {
		return time.Time{}, false
	}
	return *t.consumedAt, true
}

func (t *LoginToken) InvalidatedAt() (time.Time, bool) {
	if t.invalidatedAt == nil {
		return time.Time{}, false
	}
	return *t.invalidatedAt, true
}

func (t *LoginToken) Consume(now time.Time) error {
	now = now.UTC()
	if t.IsConsumed() {
		return ErrLoginTokenAlreadyConsumed
	}
	if t.IsInvalidated() {
		return ErrLoginTokenInvalidated
	}
	if t.IsExpired(now) {
		return ErrLoginTokenExpired
	}
	t.consumedAt = &now
	return nil
}

// Invalidate marks a pending login token as superseded; already-consumed tokens cannot be invalidated.
func (t *LoginToken) Invalidate(now time.Time) error {
	if now.IsZero() {
		return ErrInvalidLoginTokenInvalidatedAt
	}
	if t.IsConsumed() {
		return ErrLoginTokenAlreadyConsumed
	}
	if t.invalidatedAt == nil {
		t.invalidatedAt = cloneTime(&now)
	}
	return nil
}

func (t *LoginToken) IsConsumed() bool {
	return t.consumedAt != nil
}

func (t *LoginToken) IsInvalidated() bool {
	return t.invalidatedAt != nil
}

func (t *LoginToken) IsExpired(now time.Time) bool {
	return t.expiresAt == nil || !t.expiresAt.After(now)
}
