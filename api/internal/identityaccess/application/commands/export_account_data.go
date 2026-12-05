package commands

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/eduardoaugustolb/versum/api/internal/clock"
	"github.com/eduardoaugustolb/versum/api/internal/identityaccess/application"
	"github.com/eduardoaugustolb/versum/api/internal/identityaccess/domain"
)

type AcceptedTermsExport struct {
	TermsVersionID string
	Version        string
	Title          string
	Content        string
	PublishedAt    time.Time
	AcceptedAt     time.Time
}

type AccountSummary struct {
	ID          string
	Email       string
	ConfirmedAt *time.Time
}

type AccountExport struct {
	Account              AccountSummary
	Sessions             []SessionView
	AcceptedTerms        []AcceptedTermsExport
	ActiveConsentModules []string
}

type ExportAccountData struct {
	unitOfWork application.IdentityAccessUnitOfWork
	clock      clock.Clock
}

func NewExportAccountData(uow application.IdentityAccessUnitOfWork, clk clock.Clock) *ExportAccountData {
	return &ExportAccountData{unitOfWork: uow, clock: clk}
}

// Execute collects the authenticated data subject's account, sessions, and
// recoverable terms acceptances without exposing hashes, secrets, or keys.
func (uc *ExportAccountData) Execute(ctx context.Context, userID, currentSessionID string) (*AccountExport, error) {
	if strings.TrimSpace(userID) == "" {
		return nil, domain.ErrInvalidUserID
	}
	var export *AccountExport
	err := uc.unitOfWork.WithinTransaction(ctx, func(repos application.IdentityAccessUnitOfWorkRepositories) error {
		user, err := repos.Users.FindUserByID(ctx, userID)
		if err != nil {
			return fmt.Errorf("finding user: %w", err)
		}
		var confirmedAtPtr *time.Time
		if at, ok := user.ConfirmedAt(); ok {
			copied := at
			confirmedAtPtr = &copied
		}

		sessions, err := repos.Sessions.ListSessionsByUserID(ctx, userID)
		if err != nil {
			return fmt.Errorf("listing sessions: %w", err)
		}
		now := uc.clock.Now().UTC()
		sessionViews := make([]SessionView, 0, len(sessions))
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
			sessionViews = append(sessionViews, SessionView{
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

		acceptances, err := repos.TermsVersions.ListAcceptancesByUserID(ctx, userID)
		if err != nil {
			return fmt.Errorf("listing terms acceptances: %w", err)
		}
		termsExports := make([]AcceptedTermsExport, 0, len(acceptances))
		for _, acc := range acceptances {
			version, err := repos.TermsVersions.FindByID(ctx, acc.TermsVersionID)
			if err != nil {
				return fmt.Errorf("loading accepted terms version: %w", err)
			}
			termsExports = append(termsExports, AcceptedTermsExport{
				TermsVersionID: version.ID(),
				Version:        version.Version(),
				Title:          version.Title(),
				Content:        version.Content(),
				PublishedAt:    version.PublishedAt(),
				AcceptedAt:     acc.AcceptedAt,
			})
		}

		export = &AccountExport{
			Account: AccountSummary{
				ID:          user.ID(),
				Email:       user.Email().String(),
				ConfirmedAt: confirmedAtPtr,
			},
			Sessions:             sessionViews,
			AcceptedTerms:        termsExports,
			ActiveConsentModules: []string{},
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return export, nil
}
