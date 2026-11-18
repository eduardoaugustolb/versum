package outbox

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/eduardoaugustolb/versum/api/internal/id"
	"github.com/eduardoaugustolb/versum/api/internal/identityaccess/application"
	"github.com/eduardoaugustolb/versum/api/internal/identityaccess/application/events"
	outboxPorts "github.com/eduardoaugustolb/versum/api/internal/outboxevent/application"
	outboxDomain "github.com/eduardoaugustolb/versum/api/internal/outboxevent/domain"
)

type magicLinkPublisher struct {
	outbox outboxPorts.OutboxRepository
	ids    id.Generator
}

var _ application.MagicLinkEventPublisher = (*magicLinkPublisher)(nil)

func NewMagicLinkPublisher(outboxRepo outboxPorts.OutboxRepository, idGen id.Generator) *magicLinkPublisher {
	return &magicLinkPublisher{
		outbox: outboxRepo,
		ids:    idGen,
	}
}

func (p *magicLinkPublisher) PublishMagicLinkRequested(ctx context.Context, userID, loginTokenID, token string) error {
	payload, err := json.Marshal(events.MagicLinkRequestedPayload{LoginTokenID: loginTokenID, Token: token})
	if err != nil {
		return fmt.Errorf("marshaling magic link event payload: %s", err)
	}

	event, err := outboxDomain.NewEvent(
		p.ids.Generate(),
		events.MagicLinkRequested,
		userID,
		payload,
	)

	if err != nil {
		return fmt.Errorf("mouting request magic link event: %s", err)
	}

	return p.outbox.Publish(ctx, event)
}
