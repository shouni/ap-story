package repository

import (
	"context"
	"slices"
	"strings"
	"testing"
)

func putCharacterDesignImage(store *memStore, characterID, jobID string) string {
	path := "gs://test-bucket/character/" + characterID + "/" + jobID + ".png"
	store.put(path, "binary")
	return path
}

func TestDeleteCharacterDesignRemovesImageAndDesignJobState(t *testing.T) {
	t.Parallel()

	store := newMemStore()
	imagePath := putCharacterDesignImage(store, "zundamon", "c20260718-000000-eeee5555")
	// Current format: a standalone job's state is under design-jobs/ and is deleted with the job.
	statePath := "gs://test-bucket/design-jobs/c20260718-000000-eeee5555/comic_state.json"
	store.put(statePath,
		`{"version":1,"id":"c20260718-000000-eeee5555","design_sheets":[{"character_id":"zundamon","image_url":"`+imagePath+`"}]}`)

	status := newFakeStatusStore()
	repo := newTestRepositoryWithStatus(store, status)
	if err := repo.DeleteCharacterDesign(context.Background(), "zundamon", "c20260718-000000-eeee5555"); err != nil {
		t.Fatalf("DeleteCharacterDesign failed: %v", err)
	}

	if store.has(imagePath) {
		t.Error("design sheet image was not deleted")
	}
	if store.has(statePath) {
		t.Error("design job state was not deleted")
	}
	// The job is gone, so its status document goes too rather than staying in Firestore alone.
	if !slices.Contains(status.deleted, "c20260718-000000-eeee5555") {
		t.Errorf("status deletes = %v, want the design-sheet job", status.deleted)
	}
}

func TestDeleteCharacterDesignRemovesImageAndLegacyDesignOnlyState(t *testing.T) {
	t.Parallel()

	store := newMemStore()
	imagePath := putCharacterDesignImage(store, "zundamon", "c20260718-000000-aaaa1111")
	// Legacy format: a standalone job's state remains in comics/ (identified by having no chapters and deleted).
	putState(store, "c20260718-000000-aaaa1111",
		`{"version":1,"id":"c20260718-000000-aaaa1111","design_sheets":[{"character_id":"zundamon","image_url":"`+imagePath+`"}]}`)

	repo := newTestRepository(store)
	if err := repo.DeleteCharacterDesign(context.Background(), "zundamon", "c20260718-000000-aaaa1111"); err != nil {
		t.Fatalf("DeleteCharacterDesign failed: %v", err)
	}

	if store.has(imagePath) {
		t.Error("design sheet image was not deleted")
	}
	if store.has("gs://test-bucket/comics/c20260718-000000-aaaa1111/comic_state.json") {
		t.Error("legacy design-only job state was not deleted")
	}
}

func TestDeleteCharacterDesignKeepsComicStateButPrunesReference(t *testing.T) {
	t.Parallel()

	store := newMemStore()
	imagePath := putCharacterDesignImage(store, "zundamon", "c20260718-000000-bbbb2222")
	// With chapters = a comic job. The state stays; only the reference to the deleted image is removed.
	putState(store, "c20260718-000000-bbbb2222",
		`{"version":1,"id":"c20260718-000000-bbbb2222","chapters":[{"id":"ch01"}],`+
			`"design_sheets":[{"character_id":"zundamon","image_url":"`+imagePath+`"},`+
			`{"character_id":"metan","image_url":"gs://test-bucket/character/metan/other.png"}]}`)

	repo := newTestRepository(store)
	if err := repo.DeleteCharacterDesign(context.Background(), "zundamon", "c20260718-000000-bbbb2222"); err != nil {
		t.Fatalf("DeleteCharacterDesign failed: %v", err)
	}

	if store.has(imagePath) {
		t.Error("design sheet image was not deleted")
	}
	const stateURI = "gs://test-bucket/comics/c20260718-000000-bbbb2222/comic_state.json"
	if !store.has(stateURI) {
		t.Fatal("comic job state must not be deleted")
	}
	stateJSON := store.get(t, stateURI)
	if strings.Contains(string(stateJSON), imagePath) {
		t.Error("deleted image reference remains in state")
	}
	if !strings.Contains(string(stateJSON), "metan/other.png") {
		t.Error("unrelated design sheet reference was lost")
	}
}

func TestDeleteCharacterDesignWithoutStateRemovesImageOnly(t *testing.T) {
	t.Parallel()

	store := newMemStore()
	imagePath := putCharacterDesignImage(store, "zundamon", "c20260718-000000-cccc3333")

	repo := newTestRepository(store)
	if err := repo.DeleteCharacterDesign(context.Background(), "zundamon", "c20260718-000000-cccc3333"); err != nil {
		t.Fatalf("DeleteCharacterDesign failed: %v", err)
	}
	if store.has(imagePath) {
		t.Error("design sheet image was not deleted")
	}
}

func TestDeleteCharacterDesignFailsWhenImageMissing(t *testing.T) {
	t.Parallel()

	repo := newTestRepository(newMemStore())
	if err := repo.DeleteCharacterDesign(context.Background(), "zundamon", "c20260718-000000-dddd4444"); err == nil {
		t.Error("DeleteCharacterDesign for missing image succeeded, want error")
	}
}

func TestDeleteCharacterDesignRejectsInvalidJobID(t *testing.T) {
	t.Parallel()

	repo := newTestRepository(newMemStore())
	if err := repo.DeleteCharacterDesign(context.Background(), "zundamon", "../escape"); err == nil {
		t.Error("DeleteCharacterDesign with invalid job id succeeded, want error")
	}
}
