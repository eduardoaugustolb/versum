package commands

import (
	"context"
	"strings"
	"time"

	"github.com/eduardoaugustolb/versum/api/internal/clock"
	"github.com/eduardoaugustolb/versum/api/internal/identityaccess/application"
	"github.com/eduardoaugustolb/versum/api/internal/identityaccess/domain"
)

type SessionView struct {
	ID         string
	FamilyID   string
	IPAddress  string
	UserAgent  string
	ExpiresAt  time.Time
	LastUsedAt *time.Time
	RevokedAt  *time.Time
	IsCurrent  bool
	IsActive   bool
}

type ListSessions struct {
	unitOfWork application.IdentityAccessUnitOfWork
	clock      clock.Clock
}

func NewListSessions(uow application.IdentityAccessUnitOfWork, clk clock.Clock) *ListSessions {
	return &ListSessions{unitOfWork: uow, clock: clk}
}

func (uc *ListSessions) Execute(ctx context.Context, userID, currentSessionID string) ([]SessionView, error) {
	if strings.TrimSpace(userID) == "" {
		return nil, domain.ErrInvalidSessionUserID
	}
	var views []SessionView
	err := uc.unitOfWork.WithinTransaction(ctx, func(repos application.IdentityAccessUnitOfWorkRepositories) error {
		sessions, err := repos.Sessions.ListSessionsByUserID(ctx, userID)
		if err != nil {
			return err
		}
		now := uc.clock.Now().UTC()
		views = make([]SessionView, 0, len(sessions))
		for _, s := range sessions {
			var lastUsedPtr, revokedPtr *time.Time
			if t, ok := s.LastUsedAt(); ok {
				copied := t
				lastUsedPtr = &copied
			}
			if t, ok := s.RevokedAt(); ok {
				copied := t
				revokedPtr = &copied
			}
			views = append(views, SessionView{
				ID:         s.ID(),
				FamilyID:   s.FamilyID(),
				IPAddress:  s.IPAddress(),
				UserAgent:  s.UserAgent(),
				ExpiresAt:  s.ExpiresAt(),
				LastUsedAt: lastUsedPtr,
				RevokedAt:  revokedPtr,
				IsCurrent:  s.ID() == currentSessionID,
				IsActive:   s.IsValidAt(now),
			})
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return views, nil
}

type RevokeSessionByID struct {
	unitOfWork application.IdentityAccessUnitOfWork
	clock      clock.Clock
}

func NewRevokeSessionByID(uow application.IdentityAccessUnitOfWork, clk clock.Clock) *RevokeSessionByID {
	return &RevokeSessionByID{unitOfWork: uow, clock: clk}
}

func (uc *RevokeSessionByID) Execute(ctx context.Context, userID, targetSessionID string) error {
	if strings.TrimSpace(userID) == "" {
		return domain.ErrInvalidSessionUserID
	}
	if strings.TrimSpace(targetSessionID) == "" {
		return domain.ErrInvalidSessionID
	}
	return uc.unitOfWork.WithinTransaction(ctx, func(repos application.IdentityAccessUnitOfWorkRepositories) error {
		if err := repos.Sessions.LockSessionsByUserID(ctx, userID); err != nil {
			return err
		}
		target, err := repos.Sessions.FindSessionByID(ctx, targetSessionID)
		if err != nil {
			return err
		}
		// Never reveal another user's session existence.
		if target.UserID() != userID {
			return application.ErrSessionNotFound
		}
		now := uc.clock.Now().UTC()
		return repos.Sessions.RevokeSessionFamily(ctx, userID, target.FamilyID(), now)
	})
}

type RevokeAllSessions struct {
	unitOfWork application.IdentityAccessUnitOfWork
	clock      clock.Clock
}

func NewRevokeAllSessions(uow application.IdentityAccessUnitOfWork, clk clock.Clock) *RevokeAllSessions {
	return &RevokeAllSessions{unitOfWork: uow, clock: clk}
}

func (uc *RevokeAllSessions) Execute(ctx context.Context, userID string) error {
	if strings.TrimSpace(userID) == "" {
		return domain.ErrInvalidSessionUserID
	}
	return uc.unitOfWork.WithinTransaction(ctx, func(repos application.IdentityAccessUnitOfWorkRepositories) error {
		if err := repos.Sessions.LockSessionsByUserID(ctx, userID); err != nil {
			return err
		}
		now := uc.clock.Now().UTC()
		return repos.Sessions.RevokeAllSessions(ctx, userID, &now)
	})
}
