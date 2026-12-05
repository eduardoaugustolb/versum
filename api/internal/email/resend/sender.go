package resend

import (
	"context"
	"errors"
	"net/url"

	"github.com/eduardoaugustolb/versum/api/internal/email"
	"github.com/resend/resend-go/v4"
)

var ErrEmailDeliveryFailed = errors.New("email delivery failed")

type ResendSender struct {
	from   string
	client *resend.Client
}

var _ email.Sender = (*ResendSender)(nil)

func NewResendSender(apiKey, from string) *ResendSender {
	return &ResendSender{
		client: resend.NewClient(apiKey),
		from:   from,
	}
}

func NewResendSenderWithBaseURL(apiKey, from, baseURL string) (*ResendSender, error) {
	parsed, err := url.Parse(baseURL)
	if err != nil {
		return nil, err
	}
	client := resend.NewClient(apiKey)
	client.BaseURL = parsed
	return &ResendSender{
		client: client,
		from:   from,
	}, nil
}

func (s *ResendSender) Send(ctx context.Context, req email.SendRequest) error {
	params := &resend.SendEmailRequest{
		From:    s.from,
		To:      []string{req.To},
		Subject: req.Subject,
		Html:    req.HTML,
		Text:    req.Text,
	}
	options := &resend.SendEmailOptions{
		IdempotencyKey: req.IdempotencyKey,
	}

	if _, err := s.client.Emails.SendWithOptions(ctx, params, options); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if errors.Is(err, context.Canceled) {
			return context.Canceled
		}
		if errors.Is(err, context.DeadlineExceeded) {
			return context.DeadlineExceeded
		}
		return ErrEmailDeliveryFailed
	}

	return nil
}
