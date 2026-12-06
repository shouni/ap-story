package pipeline

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/shouni/go-comic-kit/comic"
	"github.com/shouni/go-comic-kit/ports"

	"github.com/shouni/ap-story/internal/domain"
)

// ImportScriptStep turns the Task's provided script into a new comic state (go-comic-kit's
// ImportScript: chapters, panels, page breaks and page layouts as written) and sets it on
// pc.Manga. It calls no AI.
//
// When a state already exists (a Cloud Tasks redelivery of compose_comic_script, which is only
// ever submitted with a freshly minted job ID) it does nothing, so the panels drawn before the
// cut-off are kept and the batch steps that follow skip them.
type ImportScriptStep struct{}

// Name returns the step name.
func (ImportScriptStep) Name() string { return "import_script" }

// Execute imports the provided script as a new state.
func (ImportScriptStep) Execute(ctx context.Context, pc *Context) error {
	if pc.Manga != nil {
		slog.InfoContext(ctx, "provided script already imported, skipping", "panels", len(pc.Manga.Panels))
		return nil
	}
	if pc.Ops.Script == nil {
		return fmt.Errorf("import_script: go-comic-kit has no script importer")
	}
	if pc.Task.Script == nil {
		return fmt.Errorf("import_script: the task carries no script")
	}

	// The ratio is recorded even when the Task names none, as for a generated work.
	aspectRatio := pc.Task.AspectRatio
	if aspectRatio == "" {
		aspectRatio = pc.Layout.AspectRatio
	}
	composition := pc.Task.PageComposition
	if composition == "" {
		composition = comic.PageCompositionLayout
	}
	manga, err := pc.Ops.Script.ImportScript(ctx, ports.ScriptRequest{
		Title:           pc.Task.Title,
		Description:     pc.Task.Description,
		Chapters:        scriptChapters(pc.Task.Script),
		CharacterIDs:    pc.Task.CharacterIDs,
		Lang:            pc.Task.Lang,
		AspectRatio:     aspectRatio,
		StyleMode:       pc.Task.StyleMode,
		PageComposition: composition,
	})
	if err != nil {
		return fmt.Errorf("import_script: %w", err)
	}
	manga.ID = pc.Task.JobID
	// Recorded so a later render_comic or regeneration draws with the same model.
	manga.ImageModel = pc.Task.ModelOverride
	pc.Manga = manga
	saveManuscript(ctx, pc)
	return nil
}

// scriptChapters converts the Task's script into go-comic-kit's request shape.
func scriptChapters(script *domain.ComicScript) []ports.ScriptChapter {
	chapters := make([]ports.ScriptChapter, len(script.Chapters))
	for c, ch := range script.Chapters {
		pages := make([]ports.ScriptPage, len(ch.Pages))
		for p, page := range ch.Pages {
			tiers := make([]ports.ScriptTier, len(page.Tiers))
			for t, tier := range page.Tiers {
				panels := make([]ports.ScriptPanel, len(tier.Panels))
				for i, panel := range tier.Panels {
					lines := make([]comic.DialogueLine, len(panel.Dialogues))
					for j, line := range panel.Dialogues {
						lines[j] = comic.DialogueLine{SpeakerID: line.SpeakerID, Text: line.Text, Kind: line.Kind}
					}
					panels[i] = ports.ScriptPanel{
						ID:           panel.ID,
						Width:        panel.Width,
						Shot:         panel.Shot,
						Setting:      panel.Setting,
						VisualAnchor: panel.VisualAnchor,
						Characters:   panel.Characters,
						Dialogues:    lines,
					}
				}
				tiers[t] = ports.ScriptTier{Height: tier.Height, Panels: panels}
			}
			pages[p] = ports.ScriptPage{Tiers: tiers}
		}
		chapters[c] = ports.ScriptChapter{Title: ch.Title, Summary: ch.Summary, Pages: pages}
	}
	return chapters
}
