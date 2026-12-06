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

// ReletterPagesStep composes Task.Pages again on a work whose pages are laid out in code, so
// edited dialogue reaches the lettering. It calls no image model: go-comic-kit places the drawn
// panels and letters them again. Empty Task.Pages means every page composed so far.
//
// It refuses a model-composed work, where composing a page is an image generation: the handler
// refuses the command first, and this is the guard for a task that reaches the worker anyway.
type ReletterPagesStep struct{}

// Name returns the step name.
func (ReletterPagesStep) Name() string { return "reletter_pages" }

// Execute composes the pages again.
func (ReletterPagesStep) Execute(ctx context.Context, pc *Context) error {
	if pc.Manga == nil {
		return fmt.Errorf("reletter_pages: manga state is nil")
	}
	if !pc.Manga.LaysOutPages() {
		return fmt.Errorf("reletter_pages: the work's pages are composed by the image model; use regenerate_page")
	}
	pages := pc.Task.Pages
	if len(pages) == 0 {
		for _, artifact := range pc.Manga.Pages {
			pages = append(pages, artifact.PageNumber)
		}
	}
	for _, page := range pages {
		manga, err := pc.Ops.Page.ComposePage(ctx, pc.Manga, page, pc.imageOptions(pc.Layout.PageImageSize))
		if err != nil {
			return fmt.Errorf("reletter_pages: page %d: %w", page, err)
		}
		pc.Manga = manga
	}
	slog.InfoContext(ctx, "relettered pages", "pages", pages)
	return nil
}
