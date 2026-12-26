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
		"Sora", "/characters/sora",
		"/characters/reference/sora/default.png", // the master reference image is used as the thumbnail
		"Riku", "/characters/riku",
		"/characters/reference/riku/default.png",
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
			"sora": {
				{JobID: "job-2", ImageURL: "gs://test-bucket/character/sora/job-2.png"},
				{JobID: "job-1", ImageURL: "gs://test-bucket/character/sora/job-1.png"},
			},
		},
	}
	h := newTestHandlerWithRepo(t, &fakeTaskQueue{}, repo)
	req := httptestRequestWithURLParam(t, http.MethodGet, "/characters/sora", "", "characterID", "sora")
	rec := httptest.NewRecorder()

	h.Character(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}
	body := rec.Body.String()
	for _, want := range []string{
		"Sora",
		"/characters/reference/sora/default.png", // master reference image
		"/characters/images/sora/job-2.png",      // generation history (newest first)
		"/characters/images/sora/job-1.png",
		"/compose/design-sheet?character_id=sora",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("body missing %q", want)
		}
	}
}

func TestServeCharacterDetailRendersMultipleReferenceAspectRatios(t *testing.T) {
	t.Parallel()

	h := newTestHandlerWithRepo(t, &fakeTaskQueue{}, &fakeComicRepository{})
	req := httptestRequestWithURLParam(t, http.MethodGet, "/characters/riku", "", "characterID", "riku")
	rec := httptest.NewRecorder()

	h.Character(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}
	body := rec.Body.String()
	for _, want := range []string{
		"/characters/reference/riku/default.png",
		"/characters/reference/riku/16x9.png",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("body missing %q", want)
		}
	}
}

func TestServeCharacterDetailRendersEmptyState(t *testing.T) {
	t.Parallel()

	h := newTestHandlerWithRepo(t, &fakeTaskQueue{}, &fakeComicRepository{})
	req := httptestRequestWithURLParam(t, http.MethodGet, "/characters/sora", "", "characterID", "sora")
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
			ImageURL: "gs://test-bucket/character/sora/" + jobID + ".png",
		})
	}
	return items
}

func TestServeCharacterDetailCapsHistoryWithLinkToFullList(t *testing.T) {
	t.Parallel()

	repo := &fakeComicRepository{
		characterHistory: map[string][]domain.CharacterDesignHistoryItem{
			"sora": manyDesignHistoryItems(characterDetailHistoryLimit + 3),
		},
	}
	h := newTestHandlerWithRepo(t, &fakeTaskQueue{}, repo)
	req := httptestRequestWithURLParam(t, http.MethodGet, "/characters/sora", "", "characterID", "sora")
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
	if !strings.Contains(body, "/characters/sora/design-sheets") {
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
			"sora": manyDesignHistoryItems(characterDetailHistoryLimit + 3),
		},
	}
	h := newTestHandlerWithRepo(t, &fakeTaskQueue{}, repo)
	req := httptestRequestWithURLParam(t, http.MethodGet, "/characters/sora/design-sheets", "", "characterID", "sora")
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
	req := httptest.NewRequest(http.MethodDelete, "/characters/sora/design-sheets/job-1", nil)
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("characterID", "sora")
	rctx.URLParams.Add("jobID", "job-1")
	req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
	rec := httptest.NewRecorder()

	h.DeleteCharacterDesign(rec, req)

	if rec.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusNoContent)
	}
	if len(repo.deletedDesigns) != 1 || repo.deletedDesigns[0] != "sora/job-1" {
		t.Errorf("deletedDesigns = %v, want [sora/job-1]", repo.deletedDesigns)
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
	req := httptestRequestWithURLParam(t, http.MethodGet, "/characters/riku", "", "characterID", "riku")
	rec := httptest.NewRecorder()

	h.Character(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}
	body := rec.Body.String()
	for _, want := range []string{
		"補助の設定画",
		`id="sheet-expressions"`, "表情", "/characters/reference/riku/expressions.png",
		`id="sheet-parts"`, "小物", "/characters/images/riku/job-9.png",
		`id="sheet-outfit"`, "別の衣装", "未登録",
		`id="sheet-parts2"`, "小物 2",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("body missing %q", want)
		}
	}
}

// TestServeCharacterDetailRendersLooks pins the looks section: each look shows its own image, the ID
// a request names and the cues it drops and adds, a look without an image reads as unregistered, and every ID shown resolves in the roster.
func TestServeCharacterDetailRendersLooks(t *testing.T) {
	t.Parallel()

	h := newTestHandlerWithRepo(t, &fakeTaskQueue{}, &fakeComicRepository{})
	req := httptestRequestWithURLParam(t, http.MethodGet, "/characters/riku", "", "characterID", "riku")
	rec := httptest.NewRecorder()

	h.Character(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}
	body := rec.Body.String()
	for _, want := range []string{
		"作品ごとの姿",
		`id="look-winter"`, "/characters/reference/riku/looks/winter.jpg", "riku@winter",
		"外す特徴", "<li>black hair</li>", "足す特徴", "<li>long coat</li>",
		`id="look-stage"`, "参照画像は未登録", "riku@stage",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("body missing %q", want)
		}
	}
	for _, look := range h.buildCharacterLooks(h.roster().GetCharacter("riku")) {
		if h.roster().GetCharacter(look.ID) == nil {
			t.Errorf("look ID %q does not resolve in the roster", look.ID)
		}
	}
}

// TestServeCharacterDetailHidesLooksWhenThereAreNone pins that a character with no looks gets no empty section.
func TestServeCharacterDetailHidesLooksWhenThereAreNone(t *testing.T) {
	t.Parallel()

	h := newTestHandlerWithRepo(t, &fakeTaskQueue{}, &fakeComicRepository{})
	req := httptestRequestWithURLParam(t, http.MethodGet, "/characters/sora", "", "characterID", "sora")
	rec := httptest.NewRecorder()

	h.Character(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}
	if strings.Contains(rec.Body.String(), "作品ごとの姿") {
		t.Error("body has the looks section for a character with no looks")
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
