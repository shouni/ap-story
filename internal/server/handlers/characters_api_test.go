package handlers

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"

	characterkit "github.com/shouni/go-character-kit/character"

	"github.com/shouni/ap-story/internal/domain"
)

func TestListCharactersReturnsAllCharacters(t *testing.T) {
	t.Parallel()

	h := newTestHandler(t, &fakeTaskQueue{})
	req := httptest.NewRequest(http.MethodGet, "/api/characters", nil)
	rec := httptest.NewRecorder()

	req.Header.Set("Accept", "application/json")
	h.Characters(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}
	var items []characterSummaryResponse
	if err := json.NewDecoder(rec.Body).Decode(&items); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}
	if len(items) != 2 {
		t.Fatalf("items = %v, want 2 entries", items)
	}
	if items[0].ID != "sora" || items[0].ReferenceURL != "gs://test-bucket/character-reference/sora/default.png" {
		t.Errorf("items[0] = %+v, unexpected", items[0])
	}
}

func TestGetCharacterDetailReturnsReferencesAndHistory(t *testing.T) {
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

	req.Header.Set("Accept", "application/json")
	h.Character(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}
	var resp characterDetailResponse
	if err := json.NewDecoder(rec.Body).Decode(&resp); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}
	if resp.ID != "sora" || resp.ReferenceURL != "gs://test-bucket/character-reference/sora/default.png" {
		t.Errorf("resp = %+v, unexpected reference", resp)
	}
	if len(resp.History) != 2 || resp.History[0].JobID != "job-2" {
		t.Errorf("resp.History = %+v, want job-2 first", resp.History)
	}
}

func TestGetCharacterDetailReturns404ForUnknownCharacter(t *testing.T) {
	t.Parallel()

	h := newTestHandler(t, &fakeTaskQueue{})
	req := httptestRequestWithURLParam(t, http.MethodGet, "/characters/unknown", "", "characterID", "unknown")
	rec := httptest.NewRecorder()

	req.Header.Set("Accept", "application/json")
	h.Character(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Errorf("status = %d, want %d", rec.Code, http.StatusNotFound)
	}
}

// TestGetCharacterDetailReturnsSheets pins that the JSON detail carries the supplementary sheets as gs:// URIs,
// which is how a caller choosing images to attach learns which aspects of the character exist.
func TestGetCharacterDetailReturnsSheets(t *testing.T) {
	t.Parallel()

	h := newTestHandlerWithRepo(t, &fakeTaskQueue{}, &fakeComicRepository{})
	req := httptestRequestWithURLParam(t, http.MethodGet, "/characters/riku", "", "characterID", "riku")
	req.Header.Set("Accept", "application/json")
	rec := httptest.NewRecorder()

	h.Character(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}
	var resp characterDetailResponse
	if err := json.NewDecoder(rec.Body).Decode(&resp); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}
	if got := resp.Sheets["expressions"]; got != "gs://test-bucket/character-reference/riku/expressions.png" {
		t.Errorf("sheets[expressions] = %q", got)
	}
	if _, ok := resp.Sheets["outfit"]; ok {
		t.Errorf("sheets has outfit, want it absent: %v", resp.Sheets)
	}
}

// TestGetCharacterDetailReturnsLooks pins that the JSON detail lists the looks by name, each with the ID a
// request names, and leaves the image out for a look that has none.
func TestGetCharacterDetailReturnsLooks(t *testing.T) {
	t.Parallel()

	h := newTestHandlerWithRepo(t, &fakeTaskQueue{}, &fakeComicRepository{})
	req := httptestRequestWithURLParam(t, http.MethodGet, "/characters/riku", "", "characterID", "riku")
	req.Header.Set("Accept", "application/json")
	rec := httptest.NewRecorder()

	h.Character(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}
	var resp characterDetailResponse
	if err := json.NewDecoder(rec.Body).Decode(&resp); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}
	want := []characterLookResponse{
		{ID: "riku@stage", AddCues: []string{"stage outfit"}},
		{
			ID:           "riku@winter",
			ReferenceURL: "gs://test-bucket/character-reference/riku/looks/winter.jpg",
			DropCues:     []string{"black hair"},
			AddCues:      []string{"long coat"},
		},
	}
	if !reflect.DeepEqual(resp.Looks, want) {
		t.Errorf("looks = %+v, want %+v", resp.Looks, want)
	}
}

// TestCharacterDetailShowsASheetRegisteredAfterStartup pins that handlers read the roster per
// request: a sheet added to characters.json after startup shows on the detail page once the roster
// reloads, instead of staying hidden until the service restarts.
func TestCharacterDetailShowsASheetRegisteredAfterStartup(t *testing.T) {
	t.Parallel()

	roster := `[{"id":"riku","name":"Riku","visual_cues":["black hair"]}]`
	live, err := characterkit.LoadLive(t.Context(), func(context.Context) ([]byte, error) { return []byte(roster), nil })
	if err != nil {
		t.Fatalf("LoadLive() error = %v", err)
	}
	h := newTestHandlerWithRepo(t, &fakeTaskQueue{}, &fakeComicRepository{})
	h.characters = live

	sheets := func() map[string]string {
		t.Helper()
		req := httptestRequestWithURLParam(t, http.MethodGet, "/characters/riku", "", "characterID", "riku")
		req.Header.Set("Accept", "application/json")
		rec := httptest.NewRecorder()
		h.Character(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
		}
		var resp characterDetailResponse
		if err := json.NewDecoder(rec.Body).Decode(&resp); err != nil {
			t.Fatalf("failed to decode response: %v", err)
		}
		return resp.Sheets
	}

	if got := sheets(); len(got) != 0 {
		t.Fatalf("sheets before the edit = %v, want none", got)
	}
	roster = `[{"id":"riku","name":"Riku","visual_cues":["black hair"],` +
		`"sheets":{"outfit":"gs://test-bucket/character-reference/riku/outfit.png"}}]`
	if changed, err := live.Reload(t.Context()); err != nil || !changed {
		t.Fatalf("Reload() = (%v, %v), want (true, nil)", changed, err)
	}
	if got := sheets()["outfit"]; got != "gs://test-bucket/character-reference/riku/outfit.png" {
		t.Errorf("sheets[outfit] after the reload = %q", got)
	}
}
