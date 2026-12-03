package resend

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/eduardoaugustolb/versum/api/internal/email"
)

func TestSendHTTPContract(t *testing.T) {
	for _, status := range []int{http.StatusOK, http.StatusUnauthorized, http.StatusTooManyRequests, http.StatusInternalServerError} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			var calls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				if r.Method != http.MethodPost || r.URL.Path != "/emails" {
					t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
				}
				if r.Header.Get("Authorization") != "Bearer test-key" || r.Header.Get("Idempotency-Key") != "event-1" {
					t.Error("missing authentication or idempotency")
				}
				var body struct {
					From                string
					To                  []string
					Subject, Html, Text string
				}
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					t.Error(err)
				}
				if body.From != "from@example.com" || len(body.To) != 1 || body.To[0] != "to@example.com" || body.Subject != "subject" || body.Html != "<p>hello</p>" || body.Text != "hello" {
					t.Errorf("unexpected body: %+v", body)
				}
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(status)
				if status == http.StatusOK {
					_, _ = w.Write([]byte(`{"id":"message-1"}`))
				} else {
					_, _ = w.Write([]byte(`{"name":"validation_error","message":"rejected for to@example.com secret-token-leak"}`))
				}
			}))
			defer server.Close()
			sender := NewResendSender("test-key", "from@example.com")
			sender.client.BaseURL, _ = url.Parse(server.URL + "/")
			err := sender.Send(t.Context(), email.SendRequest{To: "to@example.com", Subject: "subject", HTML: "<p>hello</p>", Text: "hello", IdempotencyKey: "event-1"})
			if (err == nil) != (status == http.StatusOK) {
				t.Fatalf("status %d: %v", status, err)
			}
			if err != nil {
				if !errors.Is(err, ErrEmailDeliveryFailed) {
					t.Fatalf("expected ErrEmailDeliveryFailed, got %v", err)
				}
				if strings.Contains(err.Error(), "to@example.com") || strings.Contains(err.Error(), "secret-token-leak") {
					t.Fatalf("provider error leaked sensitive detail: %v", err)
				}
			}
			if calls.Load() != 1 {
				t.Fatalf("requests = %d, want 1", calls.Load())
			}
		})
	}
}

func TestSendCanceledContext(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { t.Error("canceled request reached server") }))
	defer server.Close()
	sender := NewResendSender("test", "from@example.com")
	sender.client.BaseURL, _ = url.Parse(server.URL + "/")
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := sender.Send(ctx, email.SendRequest{}); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected cancellation, got %v", err)
	}
}
