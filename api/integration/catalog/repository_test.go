package catalog_test

import (
	"errors"
	"testing"

	"github.com/eduardoaugustolb/versum/api/integration/testdb"
	catalogpostgres "github.com/eduardoaugustolb/versum/api/internal/catalog/adapters/postgres"
	"github.com/eduardoaugustolb/versum/api/internal/catalog/domain"
	"github.com/eduardoaugustolb/versum/api/internal/database/postgres"
)

func TestRepositoryIntegration(t *testing.T) {
	ctx := t.Context()
	pool := testdb.New(t)

	if _, err := pool.Exec(ctx, `INSERT INTO books (id,"order",name,testament,chapter_count) VALUES ('gn',1,'Gênesis','old',50)`); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO verses (book_id,chapter,number,part,text) VALUES ('gn',9,1,1,'primeiro versículo'),('gn',9,9,2,'segundo'),('gn',9,9,1,'primeiro')`); err != nil {
		t.Fatal(err)
	}
	repo := catalogpostgres.NewRepository(catalogpostgres.NewDAO(postgres.NewPgxExecutor(pool)))
	dao := catalogpostgres.NewDAO(postgres.NewPgxExecutor(pool))
	books, err := dao.ListBooks(ctx)
	if err != nil || len(books) != 1 || books[0].ID != "gn" {
		t.Fatalf("unexpected books: %+v %v", books, err)
	}
	chapter, err := dao.FindChapter(ctx, "gn", 9)
	if err != nil || chapter.BookName != "Gênesis" || len(chapter.Verses) != 3 {
		t.Fatalf("unexpected chapter: %+v %v", chapter, err)
	}
	if chapter.Verses[1].Part != 1 {
		t.Fatalf("expected verses ordered by part: %+v", chapter.Verses)
	}
	_, err = dao.FindChapter(ctx, "gn", 9999)
	if !errors.Is(err, domain.ErrChapterNotFound) {
		t.Fatalf("expected not found, got %v", err)
	}
	book, _ := domain.NewBook(domain.NewBookParams{ID: "ex", Order: 2, Name: "Êxodo", Testament: domain.TestamentOld, ChapterCount: 40})
	verse, _ := domain.NewVerse(domain.NewVerseParams{BookID: "ex", Chapter: 1, Number: 1, Text: "primeira", Part: 1})
	if err := repo.ReplaceBook(ctx, book, []domain.Verse{verse}); err != nil {
		t.Fatal(err)
	}
}

func TestReplacementRemovesObsoleteVersesAndPreservesOtherBooks(t *testing.T) {
	ctx := t.Context()
	pool := testdb.New(t)
	db := postgres.NewPgxExecutor(pool)
	dao := catalogpostgres.NewDAO(db)
	if books, err := dao.ListBooks(ctx); err != nil || len(books) != 0 {
		t.Fatalf("empty catalog: %+v %v", books, err)
	}
	repo := catalogpostgres.NewRepository(dao)
	book, err := domain.NewBook(domain.NewBookParams{ID: "ex", Order: 2, Name: "Êxodo", Testament: domain.TestamentOld, ChapterCount: 40})
	if err != nil {
		t.Fatal(err)
	}
	other, err := domain.NewBook(domain.NewBookParams{ID: "gn", Order: 1, Name: "Gênesis", Testament: domain.TestamentOld, ChapterCount: 50})
	if err != nil {
		t.Fatal(err)
	}
	verse, err := domain.NewVerse(domain.NewVerseParams{BookID: "ex", Chapter: 1, Number: 1, Text: "obsolete", Part: 1})
	if err != nil {
		t.Fatal(err)
	}
	otherVerse, err := domain.NewVerse(domain.NewVerseParams{BookID: "gn", Chapter: 1, Number: 1, Text: "preserved", Part: 1})
	if err != nil {
		t.Fatal(err)
	}
	if err := repo.ReplaceBook(ctx, book, []domain.Verse{verse}); err != nil {
		t.Fatal(err)
	}
	if err := repo.ReplaceBook(ctx, other, []domain.Verse{otherVerse}); err != nil {
		t.Fatal(err)
	}
	books, err := dao.ListBooks(ctx)
	if err != nil || len(books) != 2 || books[0].ID != "gn" || books[1].ID != "ex" {
		t.Fatalf("book order: %+v %v", books, err)
	}
	replacement, err := domain.NewVerse(domain.NewVerseParams{BookID: "ex", Chapter: 2, Number: 2, Text: "replacement", Part: 1})
	if err != nil {
		t.Fatal(err)
	}
	if err := repo.ReplaceBook(ctx, book, []domain.Verse{replacement}); err != nil {
		t.Fatal(err)
	}
	if _, err := dao.FindChapter(ctx, "ex", 1); !errors.Is(err, domain.ErrChapterNotFound) {
		t.Fatalf("obsolete verse retained: %v", err)
	}
	chapter, err := dao.FindChapter(ctx, "ex", 2)
	if err != nil || len(chapter.Verses) != 1 || chapter.Verses[0].Text != "replacement" {
		t.Fatalf("replacement: %+v %v", chapter, err)
	}
	chapter, err = dao.FindChapter(ctx, "gn", 1)
	if err != nil || len(chapter.Verses) != 1 || chapter.Verses[0].Text != "preserved" {
		t.Fatalf("other book changed: %+v %v", chapter, err)
	}
	if err := repo.ReplaceBook(ctx, book, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := dao.FindChapter(ctx, "ex", 2); !errors.Is(err, domain.ErrChapterNotFound) {
		t.Fatalf("empty replacement retained verses: %v", err)
	}
}
