package handlers

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	characterkit "github.com/shouni/go-character-kit/character"

	"github.com/shouni/ap-story/internal/domain"
)

func TestServeCharactersRendersRosterWithMasterReferenceThumbnail(t *testing.T) {
	t.Parallel()

	h := newTestHandler(t, &fakeTaskQueue{})
	req := httptest.NewRequest(http.MethodGet, "/characters", nil)
	rec := httptest.NewRecorder()

	h.Characters(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}
	body := rec.Body.String()
	for _, want := range []string{
		"Zundamon", "/characters/zundamon",
		"/characters/reference/zundamon/default.png", // the master reference image is used as the thumbnail
		"Metan", "/characters/metan",
		"/characters/reference/metan/default.png",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("body missing %q", want)
		}
	}
}

func TestServeCharacterDetailRendersReferencesAndHistoryNewestFirst(t *testing.T) {
	t.Parallel()

	repo := &fakeComicRepository{
		characterHistory: map[string][]domain.CharacterDesignHistoryItem{
			"zundamon": {
				{JobID: "job-2", ImageURL: "gs://test-bucket/character/zundamon/job-2.png"},
				{JobID: "job-1", ImageURL: "gs://test-bucket/character/zundamon/job-1.png"},
			},
		},
	}
	h := newTestHandlerWithRepo(t, &fakeTaskQueue{}, repo)
	req := httptestRequestWithURLParam(t, http.MethodGet, "/characters/zundamon", "", "characterID", "zundamon")
	rec := httptest.NewRecorder()

	h.Character(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}
	body := rec.Body.String()
	for _, want := range []string{
		"Zundamon",
		"/characters/reference/zundamon/default.png", // master reference image
		"/characters/images/zundamon/job-2.png",      // generation history (newest first)
		"/characters/images/zundamon/job-1.png",
		"/compose/design-sheet?character_id=zundamon",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("body missing %q", want)
		}
	}
}

func TestServeCharacterDetailRendersMultipleReferenceAspectRatios(t *testing.T) {
	t.Parallel()

	h := newTestHandlerWithRepo(t, &fakeTaskQueue{}, &fakeComicRepository{})
	req := httptestRequestWithURLParam(t, http.MethodGet, "/characters/metan", "", "characterID", "metan")
	rec := httptest.NewRecorder()

	h.Character(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}
	body := rec.Body.String()
	for _, want := range []string{
		"/characters/reference/metan/default.png",
		"/characters/reference/metan/16x9.png",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("body missing %q", want)
		}
	}
}

func TestServeCharacterDetailRendersEmptyState(t *testing.T) {
	t.Parallel()

	h := newTestHandlerWithRepo(t, &fakeTaskQueue{}, &fakeComicRepository{})
	req := httptestRequestWithURLParam(t, http.MethodGet, "/characters/zundamon", "", "characterID", "zundamon")
	rec := httptest.NewRecorder()

	h.Character(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}
	if !strings.Contains(rec.Body.String(), "まだ生成履歴がありません") {
		t.Errorf("body missing empty state message, got: %s", rec.Body.String())
	}
}

func TestServeCharacterDetailReturns404ForUnknownCharacter(t *testing.T) {
	t.Parallel()

	h := newTestHandler(t, &fakeTaskQueue{})
	req := httptestRequestWithURLParam(t, http.MethodGet, "/characters/unknown", "", "characterID", "unknown")
	rec := httptest.NewRecorder()

	h.Character(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Errorf("status = %d, want %d", rec.Code, http.StatusNotFound)
	}
}

// manyDesignHistoryItems returns a history fixture with more items than characterDetailHistoryLimit.
func manyDesignHistoryItems(count int) []domain.CharacterDesignHistoryItem {
	items := make([]domain.CharacterDesignHistoryItem, 0, count)
	for i := count; i >= 1; i-- {
		jobID := fmt.Sprintf("job-%02d", i)
		items = append(items, domain.CharacterDesignHistoryItem{
			JobID:    jobID,
			ImageURL: "gs://test-bucket/character/zundamon/" + jobID + ".png",
		})
	}
	return items
}

func TestServeCharacterDetailCapsHistoryWithLinkToFullList(t *testing.T) {
	t.Parallel()

	repo := &fakeComicRepository{
		characterHistory: map[string][]domain.CharacterDesignHistoryItem{
			"zundamon": manyDesignHistoryItems(characterDetailHistoryLimit + 3),
		},
	}
	h := newTestHandlerWithRepo(t, &fakeTaskQueue{}, repo)
	req := httptestRequestWithURLParam(t, http.MethodGet, "/characters/zundamon", "", "characterID", "zundamon")
	rec := httptest.NewRecorder()

	h.Character(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}
	body := rec.Body.String()
	// The first 12, newest first, are shown and the rest are not
	if !strings.Contains(body, "job-15.png") || !strings.Contains(body, "job-04.png") {
		t.Errorf("body missing capped history entries")
	}
	if strings.Contains(body, "job-03.png") {
		t.Errorf("body should not contain entries beyond the cap")
	}
	if !strings.Contains(body, "/characters/zundamon/design-sheets") {
		t.Errorf("body missing link to full history page")
	}
	if !strings.Contains(body, "15件") {
		t.Errorf("body missing total history count")
	}
}

func TestServeCharacterHistoryRendersAllEntries(t *testing.T) {
	t.Parallel()

	repo := &fakeComicRepository{
		characterHistory: map[string][]domain.CharacterDesignHistoryItem{
			"zundamon": manyDesignHistoryItems(characterDetailHistoryLimit + 3),
		},
	}
	h := newTestHandlerWithRepo(t, &fakeTaskQueue{}, repo)
	req := httptestRequestWithURLParam(t, http.MethodGet, "/characters/zundamon/design-sheets", "", "characterID", "zundamon")
	rec := httptest.NewRecorder()

	h.CharacterDesignSheets(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}
	body := rec.Body.String()
	if !strings.Contains(body, "job-15.png") || !strings.Contains(body, "job-01.png") {
		t.Errorf("full history page should contain all entries")
	}
}

func TestDeleteCharacterDesignDeletesViaRepository(t *testing.T) {
	t.Parallel()

	repo := &fakeComicRepository{}
	h := newTestHandlerWithRepo(t, &fakeTaskQueue{}, repo)
	req := httptest.NewRequest(http.MethodDelete, "/characters/zundamon/design-sheets/job-1", nil)
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("characterID", "zundamon")
	rctx.URLParams.Add("jobID", "job-1")
	req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
	rec := httptest.NewRecorder()

	h.DeleteCharacterDesign(rec, req)

	if rec.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusNoContent)
	}
	if len(repo.deletedDesigns) != 1 || repo.deletedDesigns[0] != "zundamon/job-1" {
		t.Errorf("deletedDesigns = %v, want [zundamon/job-1]", repo.deletedDesigns)
	}
}

func TestDeleteCharacterDesignReturns404ForUnknownCharacter(t *testing.T) {
	t.Parallel()

	repo := &fakeComicRepository{}
	h := newTestHandlerWithRepo(t, &fakeTaskQueue{}, repo)
	req := httptest.NewRequest(http.MethodDelete, "/characters/unknown/design-sheets/job-1", nil)
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("characterID", "unknown")
	rctx.URLParams.Add("jobID", "job-1")
	req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
	rec := httptest.NewRecorder()

	h.DeleteCharacterDesign(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Errorf("status = %d, want %d", rec.Code, http.StatusNotFound)
	}
	if len(repo.deletedDesigns) != 0 {
		t.Errorf("repository delete should not be called for unknown character")
	}
}

// TestServeCharacterDetailRendersSheetsByKind pins the supplementary sheets section: every kind gets a slot,
// a registered sheet shows its image whether it sits beside the reference or at its generation path, and a
// missing kind reads as unregistered instead of disappearing (the page is where you see what is still missing).
func TestServeCharacterDetailRendersSheetsByKind(t *testing.T) {
	t.Parallel()

	h := newTestHandlerWithRepo(t, &fakeTaskQueue{}, &fakeComicRepository{})
	req := httptestRequestWithURLParam(t, http.MethodGet, "/characters/metan", "", "characterID", "metan")
	rec := httptest.NewRecorder()

	h.Character(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}
	body := rec.Body.String()
	for _, want := range []string{
		"補助の設定画",
		`id="sheet-expressions"`, "表情", "/characters/reference/metan/expressions.png",
		`id="sheet-parts"`, "小物", "/characters/images/metan/job-9.png",
		`id="sheet-outfit"`, "別の衣装", "未登録",
		`id="sheet-parts2"`, "小物 2",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("body missing %q", want)
		}
	}
}

// TestEverySheetKindHasALabel fails when go-character-kit gains a sheet kind the detail page has no
// Japanese label for (the page would fall back to showing the raw key).
func TestEverySheetKindHasALabel(t *testing.T) {
	t.Parallel()

	for _, kind := range characterkit.SheetKinds() {
		if characterSheetLabels[kind].Label == "" {
			t.Errorf("sheet kind %q has no label in characterSheetLabels", kind)
		}
	}
}
