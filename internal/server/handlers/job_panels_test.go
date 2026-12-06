package handlers

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	kitcomic "github.com/shouni/go-comic-kit/comic"
)

const panelsJobID = "c-20261206-000000-cccccccccccc"

func panelsState() *kitcomic.MangaState {
	return &kitcomic.MangaState{
		ID: panelsJobID, Title: "Song", AspectRatio: "3:4",
		Chapters: []kitcomic.Chapter{{ID: "ch01", PanelIDs: []string{"ch01-p01", "ch01-p02"}}},
		Panels: []kitcomic.Panel{
			{
				ID: "ch01-p01", ChapterID: "ch01", Shot: "wide",
				Characters: []kitcomic.PanelCharacter{{CharacterID: "metan", Prominence: kitcomic.ProminencePrimary}},
				Dialogues: []kitcomic.DialogueLine{
					{Text: "a spoken line", Kind: kitcomic.DialogueKindSpeech},
					{Text: " second line ", Kind: kitcomic.DialogueKindLyric},
					{Text: "not in the song", Kind: kitcomic.DialogueKindLyric},
				},
				Generation: &kitcomic.GenerationRecord{
					ImageURL:    "gs://test-bucket/comics/" + panelsJobID + "/images/panel_ch01-p01.png",
					AspectRatio: "9:16", ImageSize: "1K",
				},
			},
			{ID: "ch01-p02", ChapterID: "ch01"},
		},
	}
}

func getPanels(t *testing.T, repo *fakeComicRepository) (int, panelsResponse) {
	t.Helper()
	rec := httptest.NewRecorder()
	newTestHandlerWithRepo(t, &fakeTaskQueue{}, repo).JobPanels(rec,
		httptestRequestWithURLParam(t, http.MethodGet, "/jobs/"+panelsJobID+"/panels", "", "jobID", panelsJobID))
	var resp panelsResponse
	if rec.Code == http.StatusOK {
		if err := json.NewDecoder(rec.Body).Decode(&resp); err != nil {
			t.Fatalf("decode: %v", err)
		}
	}
	return rec.Code, resp
}

func TestJobPanelsMapsLyricsToManuscriptLines(t *testing.T) {
	t.Parallel()
	code, resp := getPanels(t, &fakeComicRepository{
		states:      map[string]*kitcomic.MangaState{panelsJobID: panelsState()},
		manuscripts: map[string]string{panelsJobID: "[Verse]\nfirst line\nsecond line\n"},
	})
	if code != http.StatusOK {
		t.Fatalf("status = %d, want 200", code)
	}
	if resp.Purpose != kitcomic.PurposeComic || resp.Manuscript != manuscriptKept || len(resp.Panels) != 2 {
		t.Fatalf("response = %+v, want a comic with a kept manuscript and two panels", resp)
	}
	drawn := resp.Panels[0]
	if drawn.ImageURI != "gs://test-bucket/comics/"+panelsJobID+"/images/panel_ch01-p01.png" ||
		drawn.ImageURL != "/jobs/"+panelsJobID+"/images/images/panel_ch01-p01.png" {
		t.Errorf("image = %q / %q, want the gs:// URI and the redirect path", drawn.ImageURI, drawn.ImageURL)
	}
	// The recorded request wins over the work's ratio.
	if drawn.AspectRatio != "9:16" || drawn.ImageSize != "1K" || drawn.Shot != "wide" || drawn.Characters[0].CharacterID != "metan" {
		t.Errorf("panel = %+v", drawn)
	}
	// Speech is not a lyric; the sung line is found at line 2, the other nowhere.
	if len(drawn.Lyrics) != 2 || drawn.Lyrics[0].LineIndex == nil || *drawn.Lyrics[0].LineIndex != 2 || drawn.Lyrics[1].LineIndex != nil {
		t.Errorf("lyrics = %+v, want [second line → 2, not in the song → null]", drawn.Lyrics)
	}
	pending := resp.Panels[1]
	if pending.ImageURI != "" || pending.AspectRatio != "3:4" || pending.Lyrics == nil || pending.Characters == nil {
		t.Errorf("undrawn panel = %+v, want no image, the work's ratio and empty lists", pending)
	}
}

func TestJobPanelsWithoutAManuscript(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		repo *fakeComicRepository
		want string
	}{
		"none kept":  {repo: &fakeComicRepository{}, want: manuscriptNone},
		"unreadable": {repo: &fakeComicRepository{manuscriptErr: errors.New("gcs down")}, want: manuscriptUnreadable},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			tc.repo.states = map[string]*kitcomic.MangaState{panelsJobID: panelsState()}
			code, resp := getPanels(t, tc.repo)
			if code != http.StatusOK || resp.Manuscript != tc.want {
				t.Fatalf("status = %d, manuscript = %q; want 200 with %q", code, resp.Manuscript, tc.want)
			}
			for _, l := range resp.Panels[0].Lyrics {
				if l.LineIndex != nil {
					t.Errorf("lyric %q has an index without a manuscript", l.Text)
				}
			}
		})
	}
}

func TestJobPanelsMissingWork(t *testing.T) {
	t.Parallel()
	if code, _ := getPanels(t, &fakeComicRepository{}); code != http.StatusNotFound {
		t.Errorf("status = %d, want 404", code)
	}
}
