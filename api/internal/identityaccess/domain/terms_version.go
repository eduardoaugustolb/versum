package domain

import (
	"bytes"
	"crypto/sha256"
	"strings"
	"time"
)

type TermsVersion struct {
	id            string
	version       string
	title         string
	content       string
	contentSHA256 []byte
	publishedAt   time.Time
	active        bool
}

func NewTermsVersion(id, version, title, content string, publishedAt time.Time, active bool) (*TermsVersion, error) {
	sum := sha256.Sum256([]byte(content))
	return RehydrateTermsVersion(id, version, title, content, sum[:], publishedAt, active)
}

func RehydrateTermsVersion(id, version, title, content string, contentSHA256 []byte, publishedAt time.Time, active bool) (*TermsVersion, error) {
	if strings.TrimSpace(id) == "" {
		return nil, ErrInvalidTermsVersionID
	}
	if strings.TrimSpace(version) == "" {
		return nil, ErrInvalidTermsVersion
	}
	if strings.TrimSpace(title) == "" {
		return nil, ErrInvalidTermsTitle
	}
	if strings.TrimSpace(content) == "" {
		return nil, ErrInvalidTermsContent
	}
	if publishedAt.IsZero() {
		return nil, ErrInvalidTermsPublishedAt
	}
	expected := sha256.Sum256([]byte(content))
	if len(contentSHA256) != sha256.Size || !bytes.Equal(contentSHA256, expected[:]) {
		return nil, ErrInvalidTermsContentHash
	}

	return &TermsVersion{
		id:            id,
		version:       version,
		title:         title,
		content:       content,
		contentSHA256: cloneBytes(contentSHA256),
		publishedAt:   publishedAt.UTC(),
		active:        active,
	}, nil
}

func (t *TermsVersion) ID() string             { return t.id }
func (t *TermsVersion) Version() string        { return t.version }
func (t *TermsVersion) Title() string          { return t.title }
func (t *TermsVersion) Content() string        { return t.content }
func (t *TermsVersion) ContentSHA256() []byte  { return cloneBytes(t.contentSHA256) }
func (t *TermsVersion) PublishedAt() time.Time { return t.publishedAt }
func (t *TermsVersion) IsActive() bool         { return t.active }
