package handlers

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	kitcomic "github.com/shouni/go-comic-kit/comic"

	"github.com/shouni/ap-story/internal/domain"
)

// scriptBody wraps a script's chapters in a compose_comic_script body.
func scriptBody(extra, chapters string) string {
	return `{"command": "compose_comic_script", "title": " Rooftop "` + extra + `, "script": {"chapters": ` + chapters + `}}`
}

const twoTierScript = `[{"title": "After school", "pages": [{"tiers": [
	{"panels": [{"id": "a", "shot": "wide", "visual_anchor": "rooftop at dusk",
		"dialogues": [{"kind": "narration", "text": "After school."}]}]},
	{"height": 2, "panels": [
		{"id": "b", "width": 3, "visual_anchor": "two friends",
			"characters": [{"character_id": "metan", "prominence": "primary", "position": "left"}],
			"dialogues": [{"speaker_id": "metan", "kind": "speech", "text": "Found you!"}]},
		{"id": "c", "width": 2, "shot": "close-up", "visual_anchor": "a face"}
	]}
]}]}]`

func TestComposeComicScriptEnqueuesTheScript(t *testing.T) {
	t.Parallel()
	q := &fakeTaskQueue{}
	rec := postKeyframes(t, newTestHandler(t, q), scriptBody(`, "lang": "en", "stop_after_script": true`, twoTierScript))
	if rec.Code != http.StatusAccepted {
		t.Fatalf("status = %d, want 202; body: %s", rec.Code, rec.Body.String())
	}
	task := q.lastTask
	if task.Command != domain.TaskCommandComposeComicScript || domain.ValidateJobID(task.JobID) != nil {
		t.Fatalf("task = %+v, want compose_comic_script under a minted job ID", task)
	}
	if task.Title != "Rooftop" || task.ModelOverride != "image-model" || task.Lang != "en" || !task.StopAfterScript {
		t.Errorf("task = %+v, want the trimmed title, the default image model, en and the stop", task)
	}
	if task.Script.PanelCount() != 3 || task.Script.Chapters[0].Pages[0].Tiers[1].Panels[0].Width != 3 {
		t.Errorf("script = %+v, want the three panels with their weights", task.Script)
	}
}

func TestComposeComicScriptRefusesABadScript(t *testing.T) {
	t.Parallel()
	panel := func(id string) string { return fmt.Sprintf(`{"id": %q, "visual_anchor": "x"}`, id) }
	page := func(ids ...string) string {
		var panels []string
		for _, id := range ids {
			panels = append(panels, panel(id))
		}
		return `{"tiers": [{"panels": [` + strings.Join(panels, ",") + `]}]}`
	}
	var many []string
	for i := range domain.MaxScriptPanels/3 + 1 {
		many = append(many, page(fmt.Sprintf("a%d", i), fmt.Sprintf("b%d", i), fmt.Sprintf("c%d", i)))
	}
	chapter := func(pages ...string) string { return `[{"pages": [` + strings.Join(pages, ",") + `]}]` }
	for name, body := range map[string]string{
		"no script":            `{"command": "compose_comic_script"}`,
		"no pages":             scriptBody("", `[{"title": "x", "pages": []}]`),
		"four in a tier":       scriptBody("", chapter(page("a", "b", "c", "d"))),
		"over the cap":         scriptBody("", chapter(many...)),
		"duplicate panel ID":   scriptBody("", chapter(page("a"), page("a"))),
		"no visual anchor":     scriptBody("", chapter(`{"tiers": [{"panels": [{"id": "a"}]}]}`)),
		"unknown shot":         scriptBody("", chapter(`{"tiers": [{"panels": [{"id": "a", "visual_anchor": "x", "shot": "dutch"}]}]}`)),
		"width ratio":          scriptBody("", chapter(`{"tiers": [{"panels": [{"id": "a", "visual_anchor": "x", "width": 1}, {"id": "b", "visual_anchor": "x", "width": 5}]}]}`)),
		"unknown kind":         scriptBody("", chapter(`{"tiers": [{"panels": [{"id": "a", "visual_anchor": "x", "dialogues": [{"kind": "song", "text": "la"}]}]}]}`)),
		"speech, no speaker":   scriptBody("", chapter(`{"tiers": [{"panels": [{"id": "a", "visual_anchor": "x", "dialogues": [{"kind": "speech", "text": "hi"}]}]}]}`)),
		"unregistered speaker": scriptBody("", chapter(`{"tiers": [{"panels": [{"id": "a", "visual_anchor": "x", "dialogues": [{"speaker_id": "nobody", "text": "hi"}]}]}]}`)),
		"actor off the cast":   scriptBody(`, "character_ids": ["metan"]`, chapter(`{"tiers": [{"panels": [{"id": "a", "visual_anchor": "x", "characters": [{"character_id": "zundamon"}]}]}]}`)),
		"unknown composition":  scriptBody(`, "page_composition": "collage"`, twoTierScript),
		"landscape":            scriptBody(`, "aspect_ratio": "16:9"`, twoTierScript),
		"unknown model":        scriptBody(`, "image_model": "nope"`, twoTierScript),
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

// A provided script cannot have a chapter written by Gemini over it; everything else a comic
// does still goes through.
func TestRegenerateRefusesAChapterScriptOnAProvidedScript(t *testing.T) {
	t.Parallel()
	for body, want := range map[string]int{
		`{"command": "regenerate_chapter_script", "chapter_id": "ch01"}`: http.StatusBadRequest,
		`{"command": "compose_comic_script"}`:                            http.StatusBadRequest,
		`{"command": "regenerate_page", "page": 1}`:                      http.StatusAccepted,
		`{"command": "regenerate_panel", "panel_id": "ch01-p01"}`:        http.StatusAccepted,
	} {
		q := &fakeTaskQueue{}
		h := newTestHandlerWithRepo(t, q, &fakeComicRepository{states: map[string]*kitcomic.MangaState{
			"job-1": {ID: "job-1", ScriptSource: kitcomic.ScriptSourceProvided},
		}})
		rec := httptest.NewRecorder()
		h.JobRegenerate(rec, regenerateRequest(t, body))
		if rec.Code != want {
			t.Errorf("%s: status = %d, want %d; body: %s", body, rec.Code, want, rec.Body.String())
		}
	}
}

// A work with recorded page layouts tells a caller which ratio each panel is drawn at, and how
// its pages are composed, on both the panels list and the job document.
func TestPanelsAndJobReportSlotRatiosAndComposition(t *testing.T) {
	t.Parallel()
	state := panelsState()
	state.PageComposition = kitcomic.PageCompositionLayout
	state.Panels[0].Page, state.Panels[1].Page = 1, 1
	state.PageLayouts = []kitcomic.PageLayout{{Page: 1, Tiers: []kitcomic.LayoutTier{
		{Slots: []kitcomic.LayoutSlot{{PanelID: "ch01-p01"}}},
		{Slots: []kitcomic.LayoutSlot{{PanelID: "ch01-p02"}}},
	}}}
	repo := &fakeComicRepository{states: map[string]*kitcomic.MangaState{panelsJobID: state}}

	code, resp := getPanels(t, repo)
	if code != http.StatusOK || resp.PageComposition != kitcomic.PageCompositionLayout {
		t.Fatalf("status = %d, composition = %q", code, resp.PageComposition)
	}
	// Two full-width tiers on a 3:4 page are landscape slots.
	for _, p := range resp.Panels {
		if p.SlotAspectRatio == "" || p.SlotAspectRatio == "3:4" {
			t.Errorf("%s slot ratio = %q, want a landscape ratio", p.PanelID, p.SlotAspectRatio)
		}
	}
	if resp.Panels[1].AspectRatio != resp.Panels[1].SlotAspectRatio {
		t.Errorf("an undrawn panel's ratio = %q, want its slot's %q", resp.Panels[1].AspectRatio, resp.Panels[1].SlotAspectRatio)
	}

	rec := httptest.NewRecorder()
	req := httptestRequestWithURLParam(t, http.MethodGet, "/jobs/"+panelsJobID, "", "jobID", panelsJobID)
	req.Header.Set("Accept", "application/json")
	newTestHandlerWithRepo(t, &fakeTaskQueue{}, repo).Job(rec, req)
	var doc struct {
		PageComposition  string            `json:"page_composition"`
		SlotAspectRatios map[string]string `json:"slot_aspect_ratios"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&doc); err != nil {
		t.Fatal(err)
	}
	if doc.PageComposition != kitcomic.PageCompositionLayout || len(doc.SlotAspectRatios) != 2 {
		t.Errorf("job document = %+v, want the composition and both slot ratios", doc)
	}
}
