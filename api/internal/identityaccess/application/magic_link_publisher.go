package application

import (
	"context"
)

type MagicLinkEventPublisher interface {
	PublishMagicLinkRequested(ctx context.Context, userID, loginTokenID, token string) error
	PublishEmailChangeRequested(ctx context.Context, userID, emailChangeTokenID, token string) error
}
