package events

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"

	"github.com/eduardoaugustolb/versum/api/internal/clock"
	"github.com/eduardoaugustolb/versum/api/internal/email"
	identityaccessApplication "github.com/eduardoaugustolb/versum/api/internal/identityaccess/application"
	"github.com/eduardoaugustolb/versum/api/internal/outboxevent/application"
	"github.com/eduardoaugustolb/versum/api/internal/outboxevent/domain"
)

type EmailChangeRequestedHandler struct {
	emailSender email.Sender
	tokens      identityaccessApplication.EmailChangeTokenRepository
	clock       clock.Clock
	confirmURL  url.URL
}

var _ application.EventHandler = (*EmailChangeRequestedHandler)(nil)

var ErrInvalidEmailChangeEvent = errors.New("invalid email change event")

func NewEmailChangeRequestedHandler(
	emailSender email.Sender,
	tokens identityaccessApplication.EmailChangeTokenRepository,
	clk clock.Clock,
	confirmURL string,
) (*EmailChangeRequestedHandler, error) {
	u, err := url.Parse(confirmURL)
	if err != nil || u == nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.ForceQuery || emailSender == nil || tokens == nil || clk == nil {
		return nil, ErrInvalidMagicLinkHandler
	}
	return &EmailChangeRequestedHandler{
		emailSender: emailSender,
		tokens:      tokens,
		clock:       clk,
		confirmURL:  *u,
	}, nil
}

func (h *EmailChangeRequestedHandler) Handle(ctx context.Context, event *domain.Event) error {
	if event == nil || event.EventType() != EmailChangeRequested || event.UserID() == "" {
		return ErrInvalidEmailChangeEvent
	}
	var payload EmailChangeRequestedPayload
	if err := json.Unmarshal(event.Payload(), &payload); err != nil {
		return ErrInvalidEmailChangeEvent
	}
	if strings.TrimSpace(payload.EmailChangeTokenID) == "" || strings.TrimSpace(payload.Token) == "" {
		return ErrInvalidEmailChangeEvent
	}

	token, err := h.tokens.FindByToken(ctx, payload.Token)
	if errors.Is(err, identityaccessApplication.ErrEmailChangeTokenNotFound) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("fetching email change token: %w", err)
	}
	if token == nil || token.ID() != payload.EmailChangeTokenID || token.UserID() != event.UserID() {
		return ErrInvalidEmailChangeEvent
	}
	if token.IsConsumed() || token.IsInvalidated() || token.IsExpired(h.clock.Now()) {
		return nil
	}

	link := h.confirmURL
	link.RawQuery = url.Values{"token": []string{payload.Token}}.Encode()
	expStr := token.ExpiresAt().UTC().Format("02/01/2006 às 15:04:05 UTC")
	text := fmt.Sprintf("Confirme a alteração do seu e-mail no Versum abrindo o endereço abaixo até %s:\n\n%s\n\nSe não foi você quem pediu, ignore esta mensagem.", expStr, link.String())
	html := fmt.Sprintf("<p>Confirme a alteração do seu e-mail no Versum até <strong>%s</strong>:</p><p><a href=%q rel=\"noreferrer\">Confirmar novo e-mail</a></p>", expStr, link.String())

	if token.IsExpired(h.clock.Now()) {
		return nil
	}
	return h.emailSender.Send(ctx, email.SendRequest{
		To:             token.NewEmail().String(),
		Subject:        "Confirme seu novo e-mail no Versum",
		HTML:           html,
		Text:           text,
		IdempotencyKey: "email-change/" + event.ID(),
	})
}
