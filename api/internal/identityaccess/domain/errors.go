package domain

import "errors"

var (
	ErrInvalidEmail = errors.New("invalid email")
)

var (
	ErrInvalidSessionFamilyID    = errors.New("invalid session family id")
	ErrInvalidSessionIPAddress   = errors.New("invalid session ip address")
	ErrInvalidSessionUserAgent   = errors.New("invalid session user agent")
	ErrInvalidSessionReplacement = errors.New("invalid session replacement")
	ErrSessionReused             = errors.New("replaced session reused")
	ErrInvalidSessionID          = errors.New("invalid session id")
	ErrInvalidSessionUserID      = errors.New("invalid session user id")
	ErrInvalidSessionExpiresAt   = errors.New("invalid session expires at")
	ErrInvalidSessionState       = errors.New("invalid session state")
	ErrInvalidSessionRevokedAt   = errors.New("invalid session revoked at")
	ErrInvalidSessionLastUsedAt  = errors.New("invalid session last used at")
)

var (
	ErrInvalidUserID          = errors.New("invalid user id")
	ErrInvalidUserConfirmedAt = errors.New("invalid user confirmed at")
)

var (
	ErrInvalidLoginTokenID            = errors.New("invalid login token id")
	ErrInvalidLoginTokenUserID        = errors.New("invalid login token user id")
	ErrInvalidLoginTokenExpiresAt     = errors.New("invalid login token expires at")
	ErrInvalidLoginTokenConsumedAt    = errors.New("invalid login token consumed at")
	ErrInvalidLoginTokenInvalidatedAt = errors.New("invalid login token invalidated at")
	ErrInvalidLoginTokenState         = errors.New("invalid login token state")
	ErrLoginTokenAlreadyConsumed      = errors.New("login token already consumed")
	ErrLoginTokenInvalidated          = errors.New("login token invalidated")
	ErrLoginTokenExpired              = errors.New("login token expired")
)

var (
	ErrInvalidTermsVersionID        = errors.New("invalid terms version id")
	ErrInvalidTermsVersion          = errors.New("invalid terms version")
	ErrInvalidTermsTitle            = errors.New("invalid terms title")
	ErrInvalidTermsContent          = errors.New("invalid terms content")
	ErrInvalidTermsContentHash      = errors.New("invalid terms content hash")
	ErrInvalidTermsPublishedAt      = errors.New("invalid terms published at")
	ErrInvalidTermsAcceptanceUserID = errors.New("invalid terms acceptance user id")
	ErrInvalidTermsAcceptanceTime   = errors.New("invalid terms acceptance time")
)

var (
	ErrInvalidEmailChangeTokenID            = errors.New("invalid email change token id")
	ErrInvalidEmailChangeTokenUserID        = errors.New("invalid email change token user id")
	ErrInvalidEmailChangeTokenExpiresAt     = errors.New("invalid email change token expires at")
	ErrInvalidEmailChangeTokenConsumedAt    = errors.New("invalid email change token consumed at")
	ErrInvalidEmailChangeTokenInvalidatedAt = errors.New("invalid email change token invalidated at")
	ErrInvalidEmailChangeTokenState         = errors.New("invalid email change token state")
	ErrEmailChangeTokenAlreadyConsumed      = errors.New("email change token already consumed")
	ErrEmailChangeTokenInvalidated          = errors.New("email change token invalidated")
	ErrEmailChangeTokenExpired              = errors.New("email change token expired")
)
