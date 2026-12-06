package pipeline

import (
	"context"
	"fmt"
	"log/slog"
)

// AllPagesStep composes every page of pc.Manga. It is used by compose_comic's batch generation.
// Concurrency follows go-comic-kit's Config.MaxConcurrency (MAX_CONCURRENCY).
type AllPagesStep struct {
	// When SkipGenerated is true, pages already composed are skipped (for resuming).
	SkipGenerated bool
}

// Name returns the step name.
func (AllPagesStep) Name() string { return "pages" }

// Execute composes every page of pc.Manga.
func (s AllPagesStep) Execute(ctx context.Context, pc *Context) error {
	if pc.Manga == nil {
		return fmt.Errorf("pages: manga state is nil")
	}
	if pc.Manga.IsKeyframes() {
		// A keyframe set has no pages, so render_comic on one fills in the missing panels only.
		slog.InfoContext(ctx, "keyframe state has no pages, skipping page composition")
		return nil
	}

	manga, err := pc.Ops.Page.ComposeAllPages(ctx, pc.Manga, pc.batchOptions(pc.Layout.PageImageSize, s.SkipGenerated))
	// As with panels, the state recording the successes is received even on error (see AllPanelsStep).
	if manga != nil {
		pc.Manga = manga
	}
	if err != nil {
		return fmt.Errorf("pages: %w", err)
	}
	return nil
}

// SinglePageStep composes or recomposes only the page in Task.Page.
// It is used by regenerate_page and applies the Task's Seed/EditPrompt/PromptOverride.
type SinglePageStep struct{}

// Name returns the step name.
func (SinglePageStep) Name() string { return "page" }

// Execute composes or recomposes only the page in Task.Page.
func (SinglePageStep) Execute(ctx context.Context, pc *Context) error {
	manga, err := pc.Ops.Page.ComposePage(ctx, pc.Manga, pc.Task.Page, pc.imageOptions(pc.Layout.PageImageSize))
	if err != nil {
		return fmt.Errorf("page: page %d: %w", pc.Task.Page, err)
	}
	pc.Manga = manga
	return nil
}
