package policy

import (
	"time"

	"github.com/eduardoaugustolb/versum/api/internal/identityaccess/application"
)

// MagicLinkPolicy configures issuance. Issuing a new magic link invalidates any
// pending (unconsumed, non-invalidated) tokens previously issued for the user.
type MagicLinkPolicy struct{ TTL time.Duration }

var DefaultMagicLinkPolicy = MagicLinkPolicy{TTL: 15 * time.Minute}

const (
	DefaultUnconfirmedAccountTTL = 24 * time.Hour
	DefaultPurgeBatchSize        = 100
)

func ValidateMagicLinkPolicy(p MagicLinkPolicy) error {
	if p.TTL <= 0 {
		return application.ErrInvalidMagicLinkTTL
	}
	return nil
}

func (p *MagicLinkPolicy) ApplyDefaults() {
	if p.TTL == 0 {
		p.TTL = DefaultMagicLinkPolicy.TTL
	}
}
