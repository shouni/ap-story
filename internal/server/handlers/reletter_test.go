package handlers

import (
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	kitcomic "github.com/shouni/go-comic-kit/comic"

	"github.com/shouni/ap-story/internal/domain"
)

// laidOutScriptState is scriptTestState on pages laid out in code, with page 2 composed.
func laidOutScriptState() *kitcomic.MangaState {
	state := scriptTestState()
	state.PageComposition = kitcomic.PageCompositionLayout
	state.Pages = []kitcomic.PageArtifact{
		{PageNumber: 2, Generation: &kitcomic.GenerationRecord{ImageURL: "gs://b/page2.png"}},
	}
	return state
}

const editPage2 = `{"panels":[
	{"panel_id":"ch01-p01","dialogues":[{"speaker_id":"zundamon","text":"元のセリフなのだ","kind":"speech"}]},
	{"panel_id":"ch01-p02","dialogues":[{"speaker_id":"metan","text":"直したわ","kind":"speech"}]}
]}`

// On a work laid out in code, re-lettering costs nothing, so a script edit queues it for the
// composed pages it touched.
func TestScriptEditOnALaidOutWorkQueuesRelettering(t *testing.T) {
	t.Parallel()
	q := &fakeTaskQueue{}
	h := newTestHandlerWithRepo(t, q, &fakeComicRepository{states: map[string]*kitcomic.MangaState{scriptJobID: laidOutScriptState()}})
	rec := httptest.NewRecorder()
	h.JobScriptUpdate(rec, scriptRequest(t, http.MethodPut, editPage2))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
	}
	if q.called != 1 || q.lastTask.Command != domain.TaskCommandReletterPages || !slices.Equal(q.lastTask.Pages, []int{2}) {
		t.Fatalf("queued %d, last = %+v; want reletter_pages for page 2", q.called, q.lastTask)
	}
	if !strings.Contains(rec.Body.String(), `"relettering":{"pages":[2]}`) {
		t.Errorf("response does not report the relettering: %s", rec.Body.String())
	}
}

// A model-composed work, or an edit on a page not composed yet, queues nothing.
func TestScriptEditQueuesNoReletteringWhenItWouldCostOrHasNothingToDo(t *testing.T) {
	t.Parallel()
	model := scriptTestState()
	model.Pages = laidOutScriptState().Pages
	notComposed := laidOutScriptState()
	notComposed.Pages = nil
	for name, state := range map[string]*kitcomic.MangaState{"model": model, "not composed": notComposed} {
		q := &fakeTaskQueue{}
		h := newTestHandlerWithRepo(t, q, &fakeComicRepository{states: map[string]*kitcomic.MangaState{scriptJobID: state}})
		rec := httptest.NewRecorder()
		h.JobScriptUpdate(rec, scriptRequest(t, http.MethodPut, editPage2))
		if rec.Code != http.StatusOK || q.called != 0 || strings.Contains(rec.Body.String(), "relettering") {
			t.Errorf("%s: status %d, queued %d, body %s; want nothing queued", name, rec.Code, q.called, rec.Body.String())
		}
	}
}

// reletter_pages through /regenerate is for works laid out in code only.
func TestRegenerateReletterPagesNeedsALaidOutWork(t *testing.T) {
	t.Parallel()
	body := `{"command": "reletter_pages", "pages": [1]}`
	for composition, want := range map[string]int{
		kitcomic.PageCompositionLayout: http.StatusAccepted,
		kitcomic.PageCompositionModel:  http.StatusBadRequest,
		"":                             http.StatusBadRequest,
	} {
		q := &fakeTaskQueue{}
		h := newTestHandlerWithRepo(t, q, &fakeComicRepository{states: map[string]*kitcomic.MangaState{
			"job-1": {ID: "job-1", PageComposition: composition},
		}})
		rec := httptest.NewRecorder()
		h.JobRegenerate(rec, regenerateRequest(t, body))
		if rec.Code != want {
			t.Errorf("composition %q: status = %d, want %d; body: %s", composition, rec.Code, want, rec.Body.String())
		}
	}
}
