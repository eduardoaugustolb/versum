package identityaccess

import (
	"time"

	"github.com/eduardoaugustolb/versum/api/internal/identityaccess/application/commands"
)

type issuedSessionResponse struct {
	SessionID string    `json:"session_id"`
	ExpiresAt time.Time `json:"expires_at"`
}

type sessionResponse struct {
	ID         string     `json:"id"`
	FamilyID   string     `json:"family_id"`
	IPAddress  string     `json:"ip_address,omitempty"`
	UserAgent  string     `json:"user_agent,omitempty"`
	ExpiresAt  time.Time  `json:"expires_at"`
	LastUsedAt *time.Time `json:"last_used_at,omitempty"`
	RevokedAt  *time.Time `json:"revoked_at,omitempty"`
	IsCurrent  bool       `json:"is_current"`
	IsActive   bool       `json:"is_active"`
}

func newSessionResponse(v commands.SessionView) sessionResponse {
	return sessionResponse{
		ID:         v.ID,
		FamilyID:   v.FamilyID,
		IPAddress:  v.IPAddress,
		UserAgent:  v.UserAgent,
		ExpiresAt:  v.ExpiresAt,
		LastUsedAt: v.LastUsedAt,
		RevokedAt:  v.RevokedAt,
		IsCurrent:  v.IsCurrent,
		IsActive:   v.IsActive,
	}
}

type accountSummaryResponse struct {
	ID          string     `json:"id"`
	Email       string     `json:"email"`
	ConfirmedAt *time.Time `json:"confirmed_at,omitempty"`
}

type acceptedTermsResponse struct {
	TermsVersionID string    `json:"terms_version_id"`
	Version        string    `json:"version"`
	Title          string    `json:"title"`
	Content        string    `json:"content"`
	PublishedAt    time.Time `json:"published_at"`
	AcceptedAt     time.Time `json:"accepted_at"`
}

type accountExportResponse struct {
	Account              accountSummaryResponse  `json:"account"`
	Sessions             []sessionResponse       `json:"sessions"`
	AcceptedTerms        []acceptedTermsResponse `json:"accepted_terms"`
	ActiveConsentModules []string                `json:"active_consent_modules"`
}

func newAccountExportResponse(e *commands.AccountExport) accountExportResponse {
	sessions := make([]sessionResponse, 0, len(e.Sessions))
	for _, s := range e.Sessions {
		sessions = append(sessions, newSessionResponse(s))
	}
	terms := make([]acceptedTermsResponse, 0, len(e.AcceptedTerms))
	for _, t := range e.AcceptedTerms {
		terms = append(terms, acceptedTermsResponse{
			TermsVersionID: t.TermsVersionID,
			Version:        t.Version,
			Title:          t.Title,
			Content:        t.Content,
			PublishedAt:    t.PublishedAt,
			AcceptedAt:     t.AcceptedAt,
		})
	}
	consents := e.ActiveConsentModules
	if consents == nil {
		consents = []string{}
	}
	return accountExportResponse{
		Account: accountSummaryResponse{
			ID:          e.Account.ID,
			Email:       e.Account.Email,
			ConfirmedAt: e.Account.ConfirmedAt,
		},
		Sessions:             sessions,
		AcceptedTerms:        terms,
		ActiveConsentModules: consents,
	}
}
