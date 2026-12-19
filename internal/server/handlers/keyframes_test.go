package handlers

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	kitcomic "github.com/shouni/go-comic-kit/comic"

	"github.com/shouni/ap-story/internal/domain"
)

const keyframeJobID = "c-20261206-000000-aaaaaaaaaaaa"

func postKeyframes(t *testing.T, h *Handler, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/jobs", bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.JobCreate(rec, req)
	return rec
}

func TestComposeKeyframesEnqueuesTheCutList(t *testing.T) {
	t.Parallel()
	q := &fakeTaskQueue{}
	h := newTestHandler(t, q)

	rec := postKeyframes(t, h, `{
		"command": "compose_keyframes",
		"title": " Night drive ",
		"character_ids": ["metan"],
		"cuts": [
			{"id": " c01 ", "shot": "wide", "setting": "highway", "visual_anchor": "city lights",
			 "characters": [{"character_id": "metan", "prominence": "primary"}]},
			{"id": "c02", "visual_anchor": "empty road"}
		]
	}`)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("status = %d, want 202; body: %s", rec.Code, rec.Body.String())
	}
	task := q.lastTask
	if task.Command != domain.TaskCommandComposeKeyframes || domain.ValidateJobID(task.JobID) != nil {
		t.Fatalf("task = %+v, want compose_keyframes under a minted job ID", task)
	}
	// The ratio and the model are filled in at submission, so the state records them.
	if task.AspectRatio != domain.DefaultKeyframeAspectRatio || task.ModelOverride != "image-model" {
		t.Errorf("ratio / model = %q / %q, want %s / the head of IMAGE_MODELS", task.AspectRatio, task.ModelOverride, domain.DefaultKeyframeAspectRatio)
	}
	if task.Title != "Night drive" || len(task.Cuts) != 2 || task.Cuts[0].ID != "c01" || task.Cuts[0].Characters[0].CharacterID != "metan" {
		t.Errorf("task = %+v, want the trimmed title and both cuts", task)
	}
	if got := rec.Header().Get("Location"); got != "/jobs/"+task.JobID {
		t.Errorf("Location = %q", got)
	}
}

func TestComposeKeyframesRefusesABadCutList(t *testing.T) {
	t.Parallel()
	tooMany := make([]string, domain.MaxKeyframeCuts+1)
	for i := range tooMany {
		tooMany[i] = fmt.Sprintf(`{"id": "c%d", "visual_anchor": "a"}`, i)
	}
	for name, body := range map[string]string{
		"no cuts":            `{"command": "compose_keyframes", "cuts": []}`,
		"over the cap":       `{"command": "compose_keyframes", "cuts": [` + strings.Join(tooMany, ",") + `]}`,
		"duplicate cut ID":   `{"command": "compose_keyframes", "cuts": [{"id": "a", "visual_anchor": "x"}, {"id": "a", "visual_anchor": "y"}]}`,
		"blank cut ID":       `{"command": "compose_keyframes", "cuts": [{"id": " ", "visual_anchor": "x"}]}`,
		"no visual anchor":   `{"command": "compose_keyframes", "cuts": [{"id": "a"}]}`,
		"unknown ratio":      `{"command": "compose_keyframes", "aspect_ratio": "2:1", "cuts": [{"id": "a", "visual_anchor": "x"}]}`,
		"unregistered cast":  `{"command": "compose_keyframes", "character_ids": ["nobody"], "cuts": [{"id": "a", "visual_anchor": "x"}]}`,
		"unregistered actor": `{"command": "compose_keyframes", "cuts": [{"id": "a", "visual_anchor": "x", "characters": [{"character_id": "nobody"}]}]}`,
		"actor off the cast": `{"command": "compose_keyframes", "character_ids": ["metan"], "cuts": [{"id": "a", "visual_anchor": "x", "characters": [{"character_id": "zundamon"}]}]}`,
		"unknown style":      `{"command": "compose_keyframes", "style_mode": "nope", "cuts": [{"id": "a", "visual_anchor": "x"}]}`,
		"unknown model":      `{"command": "compose_keyframes", "image_model": "nope", "cuts": [{"id": "a", "visual_anchor": "x"}]}`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			q := &fakeTaskQueue{}
			rec := postKeyframes(t, newTestHandler(t, q), body)
			if rec.Code != http.StatusBadRequest {
				t.Errorf("status = %d, want 400; body: %s", rec.Code, rec.Body.String())
			}
			if q.called != 0 {
				t.Error("a job was enqueued")
			}
		})
	}
}

func TestComposeKeyframesAcceptsLandscapeAndPortrait(t *testing.T) {
	t.Parallel()
	for _, ratio := range []string{"16:9", "9:16"} {
		q := &fakeTaskQueue{}
		rec := postKeyframes(t, newTestHandler(t, q),
			`{"command": "compose_keyframes", "aspect_ratio": "`+ratio+`", "cuts": [{"id": "a", "visual_anchor": "x"}]}`)
		if rec.Code != http.StatusAccepted || q.lastTask.AspectRatio != ratio {
			t.Errorf("%s: status = %d, ratio = %q; want 202 at %s", ratio, rec.Code, q.lastTask.AspectRatio, ratio)
		}
	}
}

func keyframeWorkHandler(t *testing.T, q *fakeTaskQueue) *Handler {
	t.Helper()
	return newTestHandlerWithRepo(t, q, &fakeComicRepository{
		states: map[string]*kitcomic.MangaState{
			keyframeJobID: {ID: keyframeJobID, Purpose: kitcomic.PurposeKeyframes},
			"job-1":       {ID: "job-1", Purpose: kitcomic.PurposeKeyframes},
		},
	})
}

// A keyframe set has no pages and no generated script; the commands that need them are refused
// before a job is queued, and a panel regeneration still goes through.
func TestRegenerateRefusesCommandsAKeyframeSetCannotRun(t *testing.T) {
	t.Parallel()
	for body, want := range map[string]int{
		`{"command": "regenerate_page", "page": 1}`:                                     http.StatusBadRequest,
		`{"command": "regenerate_chapter_script", "chapter_id": "ch01"}`:                http.StatusBadRequest,
		`{"command": "compose_keyframes", "cuts": [{"id": "a", "visual_anchor": "x"}]}`: http.StatusBadRequest,
		`{"command": "regenerate_panel", "panel_id": "ch01-p01"}`:                       http.StatusAccepted,
		`{"command": "render_comic"}`:                                                   http.StatusAccepted,
	} {
		q := &fakeTaskQueue{}
		rec := httptest.NewRecorder()
		keyframeWorkHandler(t, q).JobRegenerate(rec, regenerateRequest(t, body))
		if rec.Code != want {
			t.Errorf("%s: status = %d, want %d; body: %s", body, rec.Code, want, rec.Body.String())
		}
	}
}

func TestDuplicateRefusesAKeyframeSet(t *testing.T) {
	t.Parallel()
	q := &fakeTaskQueue{}
	rec := httptest.NewRecorder()
	keyframeWorkHandler(t, q).JobDuplicate(rec, duplicateRequest(t, keyframeJobID, `{"lang": "en"}`))
	if rec.Code != http.StatusBadRequest || q.called != 0 {
		t.Errorf("status = %d, enqueued = %d; want 400 and nothing queued", rec.Code, q.called)
	}
}

func TestJobListTakesTheKind(t *testing.T) {
	t.Parallel()
	for target, want := range map[string]domain.JobKind{
		"/jobs":                domain.JobKindComic,
		"/jobs?kind=comic":     domain.JobKindComic,
		"/jobs?kind=keyframes": domain.JobKindKeyframes,
	} {
		repo := &fakeComicRepository{}
		h := newTestHandlerWithRepo(t, &fakeTaskQueue{}, repo)
		req := httptest.NewRequest(http.MethodGet, target, nil)
		req.Header.Set("Accept", "application/json")
		rec := httptest.NewRecorder()
		h.JobList(rec, req)
		if rec.Code != http.StatusOK || repo.listedKind != want {
			t.Errorf("%s: status = %d, kind = %q; want 200 listing %q", target, rec.Code, repo.listedKind, want)
		}
	}

	// A design sheet is listed per character, and a typo must not read as an empty listing.
	for _, kind := range []string{"design_sheet", "keyframe"} {
		h := newTestHandlerWithRepo(t, &fakeTaskQueue{}, &fakeComicRepository{})
		req := httptest.NewRequest(http.MethodGet, "/jobs?kind="+kind, nil)
		req.Header.Set("Accept", "application/json")
		rec := httptest.NewRecorder()
		h.JobList(rec, req)
		if rec.Code != http.StatusBadRequest {
			t.Errorf("kind=%s: status = %d, want 400", kind, rec.Code)
		}
	}
}

func TestKeyframeListingAndDetailRender(t *testing.T) {
	t.Parallel()
	repo := &fakeComicRepository{
		historyPage: domain.ComicHistoryPage{Items: []domain.ComicHistory{{JobID: keyframeJobID, Kind: domain.JobKindKeyframes, Title: "Night drive", PanelCount: 2}}},
		states: map[string]*kitcomic.MangaState{keyframeJobID: {
			ID: keyframeJobID, Title: "Night drive", Purpose: kitcomic.PurposeKeyframes, AspectRatio: "16:9",
			Chapters: []kitcomic.Chapter{{ID: "ch01", Title: "Night drive", PanelIDs: []string{"ch01-p01"}}},
			Panels: []kitcomic.Panel{{
				ID: "ch01-p01", ChapterID: "ch01", SourceID: "cut-07", Shot: "wide",
				Setting: "Highway at night", VisualAnchor: "Headlights trail across a wet road",
				Characters: []kitcomic.PanelCharacter{{CharacterID: "zundamon", Action: "looks out the window"}},
			}},
		}},
	}
	h := newTestHandlerWithRepo(t, &fakeTaskQueue{}, repo)

	rec := httptest.NewRecorder()
	h.JobList(rec, httptest.NewRequest(http.MethodGet, "/jobs?kind=keyframes", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "2 カット") || strings.Contains(rec.Body.String(), "ページ</span>") {
		t.Errorf("listing status = %d; want the cut count and no page count", rec.Code)
	}

	rec = httptest.NewRecorder()
	h.Job(rec, httptestRequestWithURLParam(t, http.MethodGet, "/jobs/"+keyframeJobID, "", "jobID", keyframeJobID))
	body := rec.Body.String()
	if rec.Code != http.StatusOK {
		t.Fatalf("detail status = %d, want %d", rec.Code, http.StatusOK)
	}
	for _, shown := range []string{"cut-07", "Highway at night", "Headlights trail across a wet road", "looks out the window", "col-12 col-lg-6", "未生成の 1 カットを描く"} {
		if !strings.Contains(body, shown) {
			t.Errorf("the keyframe detail page does not show %q", shown)
		}
	}
	for _, hidden := range []string{"js-duplicate", "regenerate_chapter_script", "#tab-script", "ページを合成", "章とパネル"} {
		if strings.Contains(body, hidden) {
			t.Errorf("the keyframe detail page offers %q, which a keyframe set cannot run", hidden)
		}
	}
}

func TestComicOptionsListTheKeyframeChoices(t *testing.T) {
	t.Parallel()
	rec := httptest.NewRecorder()
	newTestHandler(t, &fakeTaskQueue{}).ComicOptions(rec, httptest.NewRequest(http.MethodGet, "/comic-options", nil))
	var resp comicOptionsResponse
	if err := json.NewDecoder(rec.Body).Decode(&resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if resp.MaxKeyframeCuts != domain.MaxKeyframeCuts || len(resp.KeyframeAspectRatios) == 0 || resp.KeyframeAspectRatios[0] != domain.DefaultKeyframeAspectRatio {
		t.Errorf("keyframe options = %v / %d, want the ratios (default first) and the cap", resp.KeyframeAspectRatios, resp.MaxKeyframeCuts)
	}
}

func TestCutLayoutFollowsTheRatio(t *testing.T) {
	t.Parallel()
	for ratio, want := range map[string]string{
		"16:9": "ratio-16x9",
		"":     "ratio-16x9",
		"9:16": "ratio-9x16",
		"3:4":  "ratio-3x4",
		"1:1":  "ratio-1x1",
	} {
		if _, got := cutLayout(ratio); got != want {
			t.Errorf("cutLayout(%q) ratio class = %q, want %q", ratio, got, want)
		}
	}
	wide, _ := cutLayout("16:9")
	tall, _ := cutLayout("9:16")
	if wide == tall {
		t.Errorf("landscape and vertical sets share the column class %q", wide)
	}
}
