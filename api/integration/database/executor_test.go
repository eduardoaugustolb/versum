package database_test

import (
	"github.com/eduardoaugustolb/versum/api/integration/testdb"
	"github.com/eduardoaugustolb/versum/api/internal/database/postgres"
	"testing"
)

func TestExecutorTransactionsCopyAndSavepoints(t *testing.T) {
	pool := testdb.New(t)
	ctx := t.Context()
	db := postgres.NewPgxExecutor(pool)
	if err := db.Exec(ctx, "CREATE TABLE executor_values (value integer PRIMARY KEY)"); err != nil {
		t.Fatal(err)
	}
	tx, err := db.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	if n, err := tx.CopyFrom(ctx, "executor_values", []string{"value"}, [][]any{{1}, {2}}); err != nil || n != 2 {
		t.Fatalf("copy: %d %v", n, err)
	}
	nested, err := tx.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := nested.Exec(ctx, "INSERT INTO executor_values VALUES (3)"); err != nil {
		t.Fatal(err)
	}
	if err := nested.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	var count int
	if err := db.QueryRow(ctx, "SELECT count(*) FROM executor_values").Scan(&count); err != nil || count != 0 {
		t.Fatalf("uncommitted writes visible: %d %v", count, err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	rows, err := db.Query(ctx, "SELECT value FROM executor_values ORDER BY value")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for _, want := range []int{1, 2} {
		if !rows.Next() {
			t.Fatal("missing row")
		}
		var got int
		if err := rows.Scan(&got); err != nil || got != want {
			t.Fatalf("row: %d %v", got, err)
		}
	}
	if rows.Next() || rows.Err() != nil {
		t.Fatalf("unexpected rows: %v", rows.Err())
	}
	tx, err = db.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := tx.Exec(ctx, "INSERT INTO executor_values VALUES (4)"); err != nil {
		t.Fatal(err)
	}
	if err := tx.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(ctx, "SELECT count(*) FROM executor_values").Scan(&count); err != nil || count != 2 {
		t.Fatalf("rollback: %d %v", count, err)
	}
}

func TestCopyFailureRollsBackEarlierWrites(t *testing.T) {
	pool := testdb.New(t)
	db := postgres.NewPgxExecutor(pool)
	ctx := t.Context()
	if err := db.Exec(ctx, "CREATE TABLE copy_values (value integer PRIMARY KEY)"); err != nil {
		t.Fatal(err)
	}
	tx, err := db.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	if err := tx.Exec(ctx, "INSERT INTO copy_values VALUES (1)"); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.CopyFrom(ctx, "copy_values", []string{"value"}, [][]any{{2}, {2}}); err == nil {
		t.Fatal("duplicate CopyFrom accepted")
	}
	if err := tx.Commit(ctx); err == nil {
		t.Fatal("aborted transaction committed")
	}
	var count int
	if err := db.QueryRow(ctx, "SELECT count(*) FROM copy_values").Scan(&count); err != nil || count != 0 {
		t.Fatalf("partial copy persisted: %d %v", count, err)
	}
}
