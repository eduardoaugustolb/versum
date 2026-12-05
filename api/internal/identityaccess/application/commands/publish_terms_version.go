package commands

import (
	"context"
	"errors"
	"fmt"

	"github.com/eduardoaugustolb/versum/api/internal/identityaccess/application"
	"github.com/eduardoaugustolb/versum/api/internal/identityaccess/domain"
)

// PublishTermsVersion inserts an active version and allows retries with the same terms.
func PublishTermsVersion(ctx context.Context, repo application.TermsVersionRepository, version *domain.TermsVersion) error {
	err := repo.Create(ctx, version)
	if !errors.Is(err, application.ErrTermsVersionAlreadyExists) {
		return err
	}

	existing, err := repo.FindByID(ctx, version.ID())
	if errors.Is(err, application.ErrTermsVersionNotFound) {
		return fmt.Errorf("%w: version label %q is already assigned to another ID", application.ErrTermsVersionAlreadyExists, version.Version())
	}
	if err != nil {
		return err
	}
	if existing.Version() != version.Version() || existing.Title() != version.Title() || existing.Content() != version.Content() {
		return fmt.Errorf("%w: ID %q refers to different terms", application.ErrTermsVersionAlreadyExists, version.ID())
	}
	if !existing.IsActive() {
		return fmt.Errorf("%w: ID %q", application.ErrTermsVersionInactive, version.ID())
	}
	return nil
}
