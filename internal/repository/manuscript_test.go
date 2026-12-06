package repository

import (
	"context"
	"strings"
	"testing"

	"github.com/shouni/ap-story/internal/domain"
)

const manuscriptJobID = "c-20261206-000000-bbbbbbbbbbbb"

func TestGetManuscript(t *testing.T) {
	t.Parallel()
	store := newMemStore()
	repo := newTestRepository(store)

	// Most jobs have none, and that is not an error.
	got, err := repo.GetManuscript(context.Background(), manuscriptJobID)
	if err != nil || got != "" {
		t.Fatalf("missing manuscript = %q, %v; want \"\", nil", got, err)
	}

	outputDir, _ := domain.JobOutputDir("test-bucket", manuscriptJobID)
	if err := store.Write(context.Background(), domain.ManuscriptPath(outputDir), strings.NewReader("line one\nline two\n")); err != nil {
		t.Fatalf("Write: %v", err)
	}
	got, err = repo.GetManuscript(context.Background(), manuscriptJobID)
	if err != nil || got != "line one\nline two\n" {
		t.Errorf("manuscript = %q, %v; want the saved text", got, err)
	}

	if _, err := repo.GetManuscript(context.Background(), "../x"); err == nil {
		t.Error("an invalid job ID was read")
	}
}
