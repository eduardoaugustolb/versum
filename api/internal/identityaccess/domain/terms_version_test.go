package domain_test

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"testing"
	"time"

	"github.com/eduardoaugustolb/versum/api/internal/identityaccess/domain"
)

func TestNewTermsVersionComputesHashAndCopiesBytes(t *testing.T) {
	brt := time.FixedZone("BRT", -3*60*60)
	publishedAt := time.Date(2026, time.January, 1, 9, 0, 0, 0, brt)

	terms, err := domain.NewTermsVersion("terms-v1", "v1.0.0", "Termos de uso", "Texto integral recuperavel", publishedAt, true)
	if err != nil {
		t.Fatal(err)
	}
	if terms.ID() != "terms-v1" || terms.Version() != "v1.0.0" || terms.Title() != "Termos de uso" || terms.Content() != "Texto integral recuperavel" {
		t.Fatalf("unexpected terms fields: %+v", terms)
	}
	if !terms.IsActive() {
		t.Fatal("expected active terms version")
	}
	if terms.PublishedAt().Location() != time.UTC || !terms.PublishedAt().Equal(publishedAt) {
		t.Fatalf("expected UTC publishedAt, got %v", terms.PublishedAt())
	}

	wantSum := sha256.Sum256([]byte("Texto integral recuperavel"))
	gotSum := terms.ContentSHA256()
	if !bytes.Equal(gotSum, wantSum[:]) {
		t.Fatalf("content sha256 mismatch")
	}
	// Mutating returned slice must not alter internal hash.
	gotSum[0] ^= 0xff
	if bytes.Equal(terms.ContentSHA256(), gotSum) {
		t.Fatal("ContentSHA256 did not return a defensive copy")
	}
}

func TestTermsVersionValidation(t *testing.T) {
	now := time.Date(2026, time.January, 1, 12, 0, 0, 0, time.UTC)
	validHash := sha256.Sum256([]byte("body"))

	tests := []struct {
		name      string
		id        string
		version   string
		title     string
		content   string
		hash      []byte
		published time.Time
		wantErr   error
	}{
		{"missing id", "", "v1", "title", "body", validHash[:], now, domain.ErrInvalidTermsVersionID},
		{"missing version", "id", "  ", "title", "body", validHash[:], now, domain.ErrInvalidTermsVersion},
		{"missing title", "id", "v1", "", "body", validHash[:], now, domain.ErrInvalidTermsTitle},
		{"missing content", "id", "v1", "title", "   ", validHash[:], now, domain.ErrInvalidTermsContent},
		{"zero publishedAt", "id", "v1", "title", "body", validHash[:], time.Time{}, domain.ErrInvalidTermsPublishedAt},
		{"wrong hash length", "id", "v1", "title", "body", []byte{1, 2, 3}, now, domain.ErrInvalidTermsContentHash},
		{"tampered content", "id", "v1", "title", "tampered", validHash[:], now, domain.ErrInvalidTermsContentHash},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := domain.RehydrateTermsVersion(tt.id, tt.version, tt.title, tt.content, tt.hash, tt.published, true); !errors.Is(err, tt.wantErr) {
				t.Fatalf("got %v, want %v", err, tt.wantErr)
			}
		})
	}
}
