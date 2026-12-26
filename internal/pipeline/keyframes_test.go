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

// fakeShotList imitates go-comic-kit's ImportShotList: one keyframe panel per cut.
type fakeShotList struct {
	called  int
	lastReq ports.ShotListRequest
}

func (f *fakeShotList) ImportShotList(_ context.Context, req ports.ShotListRequest) (*comic.MangaState, error) {
	f.called++
	f.lastReq = req
	state := &comic.MangaState{
		Version:     comic.StateSchemaVersion,
		Title:       req.Title,
		StyleMode:   req.StyleMode,
		AspectRatio: req.AspectRatio,
		Purpose:     comic.PurposeKeyframes,
		Chapters:    []comic.Chapter{{ID: "ch01", Title: req.Title}},
	}
	for i, shot := range req.Shots {
		state.Panels = append(state.Panels, comic.Panel{
			ID: fmt.Sprintf("ch01-p%02d", i+1), ChapterID: "ch01", SourceID: shot.ID, VisualAnchor: shot.VisualAnchor,
		})
	}
	return state, nil
}

func keyframeOps(shots *fakeShotList, panel *fakePanel, page *fakePage) *ports.Operations {
	ops := fullOps(&fakeOutline{}, &fakeChapterScript{}, &fakeDesignSheet{}, panel, page)
	ops.ShotList = shots
	return ops
}

func keyframeTask(jobID string) *domain.Task {
	return &domain.Task{
		Command:       domain.TaskCommandComposeKeyframes,
		JobID:         jobID,
		Title:         "Night drive",
		ModelOverride: "image-model",
		StyleMode:     "cel_graphic",
		Cuts: []domain.KeyframeCut{
			{ID: "c01", VisualAnchor: "city lights"},
			{ID: "c02", VisualAnchor: "hands on the wheel"},
		},
	}
}

func TestPlannerComposeKeyframesDrawsPanelsAndNoPages(t *testing.T) {
	t.Parallel()

	names := stepNames(t, &domain.Task{Command: domain.TaskCommandComposeKeyframes})
	want := []string{"load_state_if_exists", "import_cut_list", "save_state", "panels", "save_state"}
	if !slices.Equal(names, want) {
		t.Errorf("compose_keyframes plan = %v, want %v", names, want)
	}
}

func TestRunnerComposeKeyframesEndToEnd(t *testing.T) {
	t.Parallel()

	store := newMemStore()
	shots, panel, page := &fakeShotList{}, &fakePanel{}, &fakePage{}
	r, err := New(Dependencies{
		Ops:    FixedOperations(keyframeOps(shots, panel, page)),
		Reader: store,
		Writer: store,
		Bucket: "test-bucket",
		Layout: ImageLayout{AspectRatio: "3:4", PanelImageSize: "1K", PageImageSize: "2K"},
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	task := keyframeTask("job-kf")
	if err := r.Run(context.Background(), task); err != nil {
		t.Fatalf("Run: %v", err)
	}

	// No ratio on the Task means the keyframe default, not the comic layout's.
	if shots.lastReq.AspectRatio != domain.DefaultKeyframeAspectRatio || shots.lastReq.Title != "Night drive" || len(shots.lastReq.Shots) != 2 {
		t.Errorf("ShotListRequest = %+v, want the task's cuts at %s", shots.lastReq, domain.DefaultKeyframeAspectRatio)
	}
	if got := panel.calledPanels; !slices.Equal(got, []string{"ch01-p01", "ch01-p02"}) {
		t.Errorf("panels drawn = %v, want both cuts", got)
	}
	// A keyframe is a finished image, drawn at the page size and the recorded ratio.
	if panel.lastBatchOpts.ImageSize != "2K" || panel.lastBatchOpts.AspectRatio != domain.DefaultKeyframeAspectRatio || panel.lastBatchOpts.Model != "image-model" {
		t.Errorf("batch options = %+v, want 2K at %s with the task's model", panel.lastBatchOpts, domain.DefaultKeyframeAspectRatio)
	}
	if len(page.calledPages) != 0 {
		t.Errorf("pages composed = %v, want none", page.calledPages)
	}
	saved := loadSavedState(t, store, "job-kf")
	if saved == nil || !saved.IsKeyframes() || saved.ID != "job-kf" || saved.ImageModel != "image-model" {
		t.Fatalf("saved state = %+v, want the keyframe state with its ID and image model", saved)
	}
	if saved.Panels[0].Generation == nil || saved.Panels[1].Generation == nil {
		t.Error("saved state lacks the drawn panels")
	}
}

// With the sizes unset the kit fills in its defaults, and it draws a keyframe as a panel: the
// size sent must still be the page's 2K, for the whole set and for one redrawn cut. A comic's
// panel keeps passing the empty value on.
func TestKeyframeSizeWithoutAConfiguredSize(t *testing.T) {
	t.Parallel()

	tests := map[string]struct {
		purpose string
		layout  ImageLayout
		want    string
	}{
		"keyframe, unset":      {purpose: comic.PurposeKeyframes, want: "2K"},
		"keyframe, configured": {purpose: comic.PurposeKeyframes, layout: ImageLayout{PageImageSize: "1K"}, want: "1K"},
		"comic, unset":         {want: ""},
		"comic, configured":    {layout: ImageLayout{PanelImageSize: "1K", PageImageSize: "2K"}, want: "1K"},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			pc := &Context{State: State{Manga: &comic.MangaState{Purpose: tt.purpose}}, Services: Services{Layout: tt.layout}}
			if got := pc.panelImageSize(); got != tt.want {
				t.Errorf("panelImageSize() = %q, want %q", got, tt.want)
			}
		})
	}
}

// A redelivery must not import the list again over panels that are already drawn.
func TestRunnerComposeKeyframesRedeliveryKeepsDrawnPanels(t *testing.T) {
	t.Parallel()

	store := newMemStore()
	writeState(t, store, "job-kf", &comic.MangaState{
		Version: comic.StateSchemaVersion, ID: "job-kf", Purpose: comic.PurposeKeyframes,
		Chapters: []comic.Chapter{{ID: "ch01", PanelIDs: []string{"ch01-p01", "ch01-p02"}}},
		Panels: []comic.Panel{
			{ID: "ch01-p01", ChapterID: "ch01", Generation: &comic.GenerationRecord{ImageURL: "gs://out/kept.png"}},
			{ID: "ch01-p02", ChapterID: "ch01"},
		},
	})
	shots, panel := &fakeShotList{}, &fakePanel{}
	r := newTestRunner(t, store, keyframeOps(shots, panel, &fakePage{}))
	if err := r.Run(context.Background(), keyframeTask("job-kf")); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if shots.called != 0 {
		t.Errorf("ImportShotList called %d times on a redelivery, want 0", shots.called)
	}
	if !slices.Equal(panel.calledPanels, []string{"ch01-p02"}) {
		t.Errorf("panels drawn = %v, want only the missing one", panel.calledPanels)
	}
}

// render_comic on a keyframe set fills in the missing panels and composes no page.
func TestRunnerRenderComicOnKeyframesSkipsPages(t *testing.T) {
	t.Parallel()

	store := newMemStore()
	writeState(t, store, "job-kf", &comic.MangaState{
		Version: comic.StateSchemaVersion, ID: "job-kf", Purpose: comic.PurposeKeyframes, ImageModel: "m",
		Chapters: []comic.Chapter{{ID: "ch01", PanelIDs: []string{"ch01-p01"}}},
		Panels:   []comic.Panel{{ID: "ch01-p01", ChapterID: "ch01"}},
	})
	panel, page := &fakePanel{}, &fakePage{}
	r := newTestRunner(t, store, keyframeOps(&fakeShotList{}, panel, page))
	if err := r.Run(context.Background(), &domain.Task{Command: domain.TaskCommandRenderComic, JobID: "job-kf"}); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if len(panel.calledPanels) != 1 || len(page.calledPages) != 0 {
		t.Errorf("panels = %v, pages = %v, want one panel and no page", panel.calledPanels, page.calledPages)
	}
}

// The manuscript is kept beside the state, so panel lyrics can be mapped back to its lines.
func TestRunnerComposeComicKeepsTheManuscript(t *testing.T) {
	t.Parallel()

	store := newMemStore()
	r := newTestRunner(t, store, completeOps())
	task := &domain.Task{Command: domain.TaskCommandComposeComic, JobID: "job-ms", SourceText: "line one\nline two", StopAfterScript: true}
	if err := r.Run(context.Background(), task); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if got := string(store.files["gs://test-bucket/comics/job-ms/source.txt"]); got != "line one\nline two" {
		t.Errorf("source.txt = %q, want the manuscript", got)
	}
}
