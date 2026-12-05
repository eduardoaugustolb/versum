// Package application defines use cases and their observable outcomes.
package application

import "errors"

var (
	ErrEmailRateLimitExceeded    = errors.New("email issuance rate limit exceeded")
	ErrEmailRateLimitUnavailable = errors.New("email issuance rate limit unavailable")
	ErrInvalidSessionTTL         = errors.New("invalid session ttl")
	ErrInvalidSessionSecret      = errors.New("invalid session secret")
	ErrUserNotFound              = errors.New("user not found")
	ErrUserAlreadyExists         = errors.New("user already exists")
	ErrSessionNotFound           = errors.New("session not found")
	ErrSessionAlreadyExists      = errors.New("session already exists")
	ErrSessionExpired            = errors.New("session expired")
	ErrLoginTokenNotFound        = errors.New("login token not found")
	ErrLoginTokenAlreadyExists   = errors.New("login token already exists")
	ErrInvalidMagicLinkTTL       = errors.New("invalid magic link ttl")
	ErrTermsVersionNotFound      = errors.New("terms version not found")
	ErrTermsVersionInactive      = errors.New("terms version inactive")
	ErrTermsVersionAlreadyExists = errors.New("terms version already exists")
	ErrInvalidUnconfirmedUserTTL   = errors.New("invalid unconfirmed user ttl")
	ErrInvalidPurgeBatchSize       = errors.New("invalid purge batch size")
	ErrEmailAlreadyInUse           = errors.New("email already in use")
	ErrEmailUnchanged              = errors.New("email unchanged")
	ErrEmailChangeTokenNotFound    = errors.New("email change token not found")
	ErrEmailChangeTokenAlreadyExists = errors.New("email change token already exists")
	ErrUserNotConfirmed            = errors.New("user not confirmed")
	ErrInvalidRetentionTTL         = errors.New("invalid retention ttl")
)
