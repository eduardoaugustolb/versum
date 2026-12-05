package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5/pgxpool"

	databasepg "github.com/eduardoaugustolb/versum/api/internal/database/postgres"
	identitypg "github.com/eduardoaugustolb/versum/api/internal/identityaccess/adapters/postgres"
	"github.com/eduardoaugustolb/versum/api/internal/identityaccess/application/commands"
	"github.com/eduardoaugustolb/versum/api/internal/identityaccess/domain"
)

func main() {
	id := flag.String("id", "", "stable terms ID sent by the client")
	label := flag.String("version", "", "published version label")
	title := flag.String("title", "", "published title")
	file := flag.String("file", "", "path to the approved UTF-8 terms document")
	flag.Parse()

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := run(ctx, *id, *label, *title, *file); err != nil {
		fmt.Fprintf(os.Stderr, "terms seed failed: %v\n", err)
		os.Exit(1)
	}
	fmt.Printf("active terms_version_id=%s\n", strings.TrimSpace(*id))
}

func run(ctx context.Context, id, label, title, path string) error {
	if path == "" {
		return fmt.Errorf("-file is required")
	}
	content, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("reading terms file: %w", err)
	}
	if !utf8.Valid(content) || strings.ContainsRune(string(content), 0) {
		return fmt.Errorf("terms file must contain UTF-8 text without NUL characters")
	}
	version, err := domain.NewTermsVersion(strings.TrimSpace(id), strings.TrimSpace(label), strings.TrimSpace(title), string(content), time.Now(), true)
	if err != nil {
		return err
	}

	databaseURL := strings.TrimSpace(os.Getenv("DATABASE_URL"))
	if databaseURL == "" {
		return fmt.Errorf("DATABASE_URL is required")
	}
	pool, err := pgxpool.New(ctx, databaseURL)
	if err != nil {
		return fmt.Errorf("invalid database configuration")
	}
	defer pool.Close()

	repo := identitypg.NewTermsVersionRepository(identitypg.NewDAO(databasepg.NewPgxExecutor(pool)))
	return commands.PublishTermsVersion(ctx, repo, version)
}
