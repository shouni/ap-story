package pipeline

import (
	"context"
	"fmt"
	"slices"
	"testing"

	"github.com/shouni/go-comic-kit/comic"
	"github.com/shouni/go-comic-kit/ports"

	"github.com/shouni/ap-story/internal/domain"
)

// fakeScriptImporter imitates go-comic-kit's ImportScript: one panel per script panel, the
// chapters and pages in order.
type fakeScriptImporter struct {
	called  int
	lastReq ports.ScriptRequest
}

func (f *fakeScriptImporter) ImportScript(_ context.Context, req ports.ScriptRequest) (*comic.MangaState, error) {
	f.called++
	f.lastReq = req
	state := &comic.MangaState{
		Version: comic.StateSchemaVersion, Title: req.Title, Lang: req.Lang, AspectRatio: req.AspectRatio,
		StyleMode: req.StyleMode, ScriptSource: comic.ScriptSourceProvided, PageComposition: req.PageComposition,
	}
	page := 0
	for c, ch := range req.Chapters {
		chapterID := fmt.Sprintf("ch%02d", c+1)
		state.Chapters = append(state.Chapters, comic.Chapter{ID: chapterID, Title: ch.Title})
		n := 0
		for _, p := range ch.Pages {
			page++
			for _, tier := range p.Tiers {
				for _, panel := range tier.Panels {
					n++
					state.Panels = append(state.Panels, comic.Panel{
						ID: fmt.Sprintf("%s-p%02d", chapterID, n), ChapterID: chapterID, Page: page,
						SourceID: panel.ID, VisualAnchor: panel.VisualAnchor, Dialogues: panel.Dialogues,
					})
				}
			}
		}
	}
	return state, nil
}

func scriptOps(importer *fakeScriptImporter, panel *fakePanel, page *fakePage) *ports.Operations {
	ops := fullOps(&fakeOutline{}, &fakeChapterScript{}, &fakeDesignSheet{}, panel, page)
	ops.Script = importer
	return ops
}

func scriptTask(jobID string) *domain.Task {
	return &domain.Task{
		Command: domain.TaskCommandComposeComicScript, JobID: jobID, Title: "Rooftop",
		ModelOverride: "image-model", Lang: "en", SourceText: "the manuscript",
		Script: &domain.ComicScript{Chapters: []domain.ComicScriptChapter{{Title: "One", Pages: []domain.ComicScriptPage{
			{Tiers: []domain.ComicScriptTier{
				{Panels: []domain.ComicScriptPanel{{ID: "a", VisualAnchor: "rooftop", Shot: "wide"}}},
				{Height: 2, Panels: []domain.ComicScriptPanel{
					{ID: "b", Width: 3, VisualAnchor: "two friends", Dialogues: []domain.ScriptDialogue{{SpeakerID: "sora", Text: "Hi", Kind: "speech"}}},
					{ID: "c", Width: 2, VisualAnchor: "a face"},
				}},
			}},
		}}}},
	}
}

func TestPlannerComposeComicScript(t *testing.T) {
	t.Parallel()

	names := stepNames(t, &domain.Task{Command: domain.TaskCommandComposeComicScript})
	want := []string{"load_state_if_exists", "import_script", "save_state", "panels", "save_state", "pages", "save_state"}
	if !slices.Equal(names, want) {
		t.Errorf("compose_comic_script plan = %v, want %v", names, want)
	}
	names = stepNames(t, &domain.Task{Command: domain.TaskCommandComposeComicScript, StopAfterScript: true})
	if !slices.Equal(names, want[:3]) {
		t.Errorf("compose_comic_script plan with stop_after_script = %v, want %v", names, want[:3])
	}
}

func TestRunnerComposeComicScriptEndToEnd(t *testing.T) {
	t.Parallel()

	store := newMemStore()
	importer, panel, page := &fakeScriptImporter{}, &fakePanel{}, &fakePage{}
	r := newTestRunner(t, store, scriptOps(importer, panel, page))
	if err := r.Run(context.Background(), scriptTask("job-sc")); err != nil {
		t.Fatalf("Run: %v", err)
	}

	req := importer.lastReq
	// No composition on the Task means pages laid out in code; no ratio means the deployment's.
	if req.PageComposition != comic.PageCompositionLayout || req.Lang != "en" || req.Title != "Rooftop" {
		t.Errorf("ScriptRequest = %+v, want layout composition and the task's lang and title", req)
	}
	tier := req.Chapters[0].Pages[0].Tiers[1]
	if tier.Height != 2 || tier.Panels[0].Width != 3 || tier.Panels[0].Dialogues[0].SpeakerID != "sora" {
		t.Errorf("second tier = %+v, want the script's weights and dialogue", tier)
	}
	if !slices.Equal(panel.calledPanels, []string{"ch01-p01", "ch01-p02", "ch01-p03"}) || len(page.calledPages) == 0 {
		t.Errorf("panels = %v, pages = %v; want every panel drawn and the pages composed", panel.calledPanels, page.calledPages)
	}
	saved := loadSavedState(t, store, "job-sc")
	if saved == nil || saved.ID != "job-sc" || saved.ImageModel != "image-model" || !saved.IsProvidedScript() {
		t.Fatalf("saved state = %+v, want the imported state with its ID and image model", saved)
	}
	if _, err := store.Open(context.Background(), domain.ManuscriptPath("gs://test-bucket/comics/job-sc")); err != nil {
		t.Errorf("the manuscript was not kept: %v", err)
	}
}

// A redelivery must not import the script again over panels that are already drawn.
func TestRunnerComposeComicScriptRedeliveryKeepsDrawnPanels(t *testing.T) {
	t.Parallel()

	store := newMemStore()
	writeState(t, store, "job-sc", &comic.MangaState{
		Version: comic.StateSchemaVersion, ID: "job-sc", ScriptSource: comic.ScriptSourceProvided,
		Chapters: []comic.Chapter{{ID: "ch01"}},
		Panels: []comic.Panel{
			{ID: "ch01-p01", ChapterID: "ch01", Page: 1, Generation: &comic.GenerationRecord{ImageURL: "gs://out/kept.png"}},
			{ID: "ch01-p02", ChapterID: "ch01", Page: 1},
		},
	})
	importer, panel := &fakeScriptImporter{}, &fakePanel{}
	r := newTestRunner(t, store, scriptOps(importer, panel, &fakePage{}))
	if err := r.Run(context.Background(), scriptTask("job-sc")); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if importer.called != 0 {
		t.Errorf("ImportScript called %d times on a redelivery, want 0", importer.called)
	}
	if !slices.Equal(panel.calledPanels, []string{"ch01-p02"}) {
		t.Errorf("panels drawn = %v, want only the missing one", panel.calledPanels)
	}
}

func TestReletterPagesComposesTheGivenOrEveryComposedPage(t *testing.T) {
	t.Parallel()
	state := func(composition string) *comic.MangaState {
		return &comic.MangaState{
			Version: comic.StateSchemaVersion, ID: "job-rl", PageComposition: composition,
			Chapters: []comic.Chapter{{ID: "ch01"}},
			Panels:   []comic.Panel{{ID: "ch01-p01", ChapterID: "ch01", Page: 1}, {ID: "ch01-p02", ChapterID: "ch01", Page: 2}},
			Pages: []comic.PageArtifact{
				{PageNumber: 1, Generation: &comic.GenerationRecord{ImageURL: "gs://out/1.png"}},
				{PageNumber: 2, Generation: &comic.GenerationRecord{ImageURL: "gs://out/2.png"}},
			},
		}
	}
	for name, tc := range map[string]struct {
		composition string
		pages, want []int
		fails       bool
	}{
		"given pages": {composition: comic.PageCompositionLayout, pages: []int{2}, want: []int{2}},
		"every page":  {composition: comic.PageCompositionLayout, want: []int{1, 2}},
		"model work":  {composition: comic.PageCompositionModel, fails: true},
	} {
		store := newMemStore()
		writeState(t, store, "job-rl", state(tc.composition))
		page := &fakePage{}
		r := newTestRunner(t, store, fullOps(&fakeOutline{}, &fakeChapterScript{}, &fakeDesignSheet{}, &fakePanel{}, page))
		err := r.Run(context.Background(), &domain.Task{Command: domain.TaskCommandReletterPages, JobID: "job-rl", Pages: tc.pages})
		if (err != nil) != tc.fails {
			t.Fatalf("%s: Run error = %v, want failure %v", name, err, tc.fails)
		}
		if !slices.Equal(page.calledPages, tc.want) {
			t.Errorf("%s: composed %v, want %v", name, page.calledPages, tc.want)
		}
	}
}
