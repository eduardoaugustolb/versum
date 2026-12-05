package domain

import (
	"strings"
	"time"
)

type User struct {
	id          string
	email       Email
	confirmedAt *time.Time
}

// NewUser creates a provisional unconfirmed user until email control is verified.
func NewUser(id string, emailRaw string) (*User, error) {
	return RehydrateUser(id, emailRaw, nil)
}

func RehydrateUser(id string, emailRaw string, confirmedAt *time.Time) (*User, error) {
	if strings.TrimSpace(id) == "" {
		return nil, ErrInvalidUserID
	}
	email, err := ParseEmail(emailRaw)
	if err != nil {
		return nil, err
	}
	if confirmedAt != nil && confirmedAt.IsZero() {
		return nil, ErrInvalidUserConfirmedAt
	}

	return &User{
		id:          id,
		email:       email,
		confirmedAt: cloneTime(confirmedAt),
	}, nil
}

func (u *User) ID() string {
	return u.id
}

func (u *User) Email() Email {
	return u.email
}

func (u *User) ConfirmedAt() (time.Time, bool) {
	if u.confirmedAt == nil {
		return time.Time{}, false
	}
	return *u.confirmedAt, true
}

func (u *User) IsConfirmed() bool {
	return u.confirmedAt != nil
}

// Confirm marks the account as confirmed, preserving the first confirmation timestamp.
func (u *User) Confirm(at time.Time) error {
	if at.IsZero() {
		return ErrInvalidUserConfirmedAt
	}
	if u.confirmedAt == nil {
		u.confirmedAt = cloneTime(&at)
	}
	return nil
}
