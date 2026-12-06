package pipeline

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/shouni/go-comic-kit/ports"

	"github.com/shouni/ap-story/internal/domain"
)

// ImportCutListStep turns the Task's cut list into a keyframe state (go-comic-kit's
// ImportShotList) and sets it on pc.Manga. It calls no AI.
//
// When a state already exists (a Cloud Tasks redelivery of compose_keyframes, which is only
// ever submitted with a freshly minted job ID) it does nothing, so the panels drawn before the
// cut-off are kept and the batch step that follows skips them.
type ImportCutListStep struct{}

// Name returns the step name.
func (ImportCutListStep) Name() string { return "import_cut_list" }

// Execute imports the cut list as a new keyframe state.
func (ImportCutListStep) Execute(ctx context.Context, pc *Context) error {
	if pc.Manga != nil {
		slog.InfoContext(ctx, "keyframe state already exists, skipping import", "panels", len(pc.Manga.Panels))
		return nil
	}
	if pc.Ops.ShotList == nil {
		return fmt.Errorf("import_cut_list: go-comic-kit has no shot list importer")
	}

	aspectRatio := pc.Task.AspectRatio
	if aspectRatio == "" {
		aspectRatio = domain.DefaultKeyframeAspectRatio
	}
	shots := make([]ports.Shot, len(pc.Task.Cuts))
	for i, cut := range pc.Task.Cuts {
		shots[i] = ports.Shot{
			ID:           cut.ID,
			Shot:         cut.Shot,
			Setting:      cut.Setting,
			VisualAnchor: cut.VisualAnchor,
			Characters:   cut.Characters,
		}
	}
	manga, err := pc.Ops.ShotList.ImportShotList(ctx, ports.ShotListRequest{
		Title:        pc.Task.Title,
		Shots:        shots,
		CharacterIDs: pc.Task.CharacterIDs,
		AspectRatio:  aspectRatio,
		StyleMode:    pc.Task.StyleMode,
	})
	if err != nil {
		return fmt.Errorf("import_cut_list: %w", err)
	}
	manga.ID = pc.Task.JobID
	// Recorded so a later regenerate_panel or render_comic draws with the same model.
	manga.ImageModel = pc.Task.ModelOverride
	pc.Manga = manga
	return nil
}
