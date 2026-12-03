package events

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"strings"
	"testing"
	"time"

	identity "github.com/eduardoaugustolb/versum/api/internal/identityaccess/application"
	"github.com/eduardoaugustolb/versum/api/internal/identityaccess/domain"
	outbox "github.com/eduardoaugustolb/versum/api/internal/outboxevent/domain"
)

type emailChangeTokenReader struct {
	identity.EmailChangeTokenRepository
	token *domain.EmailChangeToken
	err   error
}

func (r *emailChangeTokenReader) FindByToken(context.Context, string) (*domain.EmailChangeToken, error) {
	return r.token, r.err
}

func TestEmailChangeHandlerDeliveryAndSkips(t *testing.T) {
	now := time.Date(2026, 10, 22, 12, 0, 0, 0, time.UTC)
	newEmail, _ := domain.ParseEmail("new-address@example.com")
	tok, _ := domain.NewEmailChangeToken("ec-1", "user-1", newEmail, now.Add(15*time.Minute), now)
	sender := &senderSpy{}
	handler, err := NewEmailChangeRequestedHandler(sender, &emailChangeTokenReader{token: tok}, &deliveryClock{now: now}, "https://app.example.com/email-change/confirm")
	if err != nil {
		t.Fatal(err)
	}
	secret := "change-secret+1"
	payload, _ := json.Marshal(EmailChangeRequestedPayload{EmailChangeTokenID: tok.ID(), Token: secret})
	event, _ := outbox.NewEvent("ev-1", EmailChangeRequested, "user-1", payload)
	if err := handler.Handle(t.Context(), event); err != nil {
		t.Fatal(err)
	}
	if len(sender.requests) != 1 || sender.requests[0].To != newEmail.String() || sender.requests[0].IdempotencyKey != "email-change/ev-1" {
		t.Fatalf("unexpected email change delivery: %+v", sender.requests)
	}
	wantLink := "https://app.example.com/email-change/confirm?" + url.Values{"token": []string{secret}}.Encode()
	if !strings.Contains(sender.requests[0].Text, wantLink) {
		t.Fatalf("missing confirm link in text: %s", sender.requests[0].Text)
	}

	_ = tok.Invalidate(now)
	if err := handler.Handle(t.Context(), event); err != nil {
		t.Fatal(err)
	}
	if len(sender.requests) != 1 {
		t.Fatal("invalidated email change token must not send email")
	}

	missingHandler, _ := NewEmailChangeRequestedHandler(sender, &emailChangeTokenReader{err: identity.ErrEmailChangeTokenNotFound}, &deliveryClock{now: now}, "https://app.example.com/email-change/confirm")
	if err := missingHandler.Handle(t.Context(), event); err != nil {
		t.Fatal(err)
	}
	if _, err := NewEmailChangeRequestedHandler(sender, &emailChangeTokenReader{}, &deliveryClock{}, "http://insecure.example.com"); !errors.Is(err, ErrInvalidMagicLinkHandler) {
		t.Fatal("must require https url")
	}
}
