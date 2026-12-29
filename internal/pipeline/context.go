// Package pipeline provides the worker pipeline that runs go-comic-kit operations in order
// according to the command of a domain.Task.
package pipeline

import (
	"cmp"
	"context"
	"log/slog"

	"github.com/shouni/go-comic-kit/comic"
	"github.com/shouni/go-comic-kit/ports"
	"github.com/shouni/go-comic-kit/store"
	"github.com/shouni/go-remote-io/remoteio"

	"github.com/shouni/ap-story/internal/domain"
)

// State holds the values that change while the pipeline runs.
type State struct {
	Task *domain.Task
	// Manga is the MangaState being worked on. Steps read and write it.
	// It is created from nil only by the first step of compose_comic (Outline).
	Manga *comic.MangaState
	// OutputDir is the GCS URI holding this job's artifacts. For a comic job it points at
	// comics/{jobID}. For a standalone design sheet whose comic state is not found,
	// LoadStateStepOptional switches it to DesignJobOutputDir.
	OutputDir string
	// DesignJobOutputDir is where the state of a standalone design-sheet job is saved
	// (design-jobs/{jobID}).
	DesignJobOutputDir string
	// CharacterOutputDir is the bucket root URI where shared character assets
	// (design sheets and so on) that belong to no job are saved.
	CharacterOutputDir string
}

// ImageLayout is the aspect ratio and resolution of generated images.
// go-comic-kit does not hold them as configuration; it receives them on every generation.
type ImageLayout struct {
	// AspectRatio is shared by panels, pages and design sheets.
	// If they differ, the reference-image consistency silently stops working, so it is one value.
	AspectRatio string
	// PanelImageSize / PageImageSize are the resolutions. They are separate because cost applies per panel.
	PanelImageSize string
	PageImageSize  string
}

// ScriptFormat is the format a script mode declares for its works: who may appear and how
// long the work may run. The zero value means no format of its own (everyone, the deployment's
// limits).
type ScriptFormat struct {
	Cast        []string
	MaxChapters int
	MaxPanels   int
	// MaxPanelsPerPage is the page limit of the mode's works; 0 is the deployment's.
	MaxPanelsPerPage int
}

// ScriptFormats resolves a script mode name into its format. The empty name is the default mode.
type ScriptFormats interface {
	ScriptFormat(mode string) ScriptFormat
}

// Services are external dependencies fixed for the duration of a run. Steps only refer to them
// and never rewrite them.
type Services struct {
	Ops    *ports.Operations
	Reader ports.ContentReader
	Writer remoteio.Writer
	// Layout is the aspect ratio and resolution of generated images.
	Layout ImageLayout
	// Formats resolves a script mode's format. Nil means no mode declares one.
	Formats ScriptFormats
	// Copier copies stored objects, for duplicate_comic. Nil makes that command fail.
	Copier Copier
	// Bucket is the name of the GCS bucket holding job artifacts (without gs://), for the one
	// step that reads another job's directory (duplicate_comic).
	Bucket string
}

// scriptFormat returns the format of the given script mode.
func (pc *Context) scriptFormat(mode string) ScriptFormat {
	if pc.Formats == nil {
		return ScriptFormat{}
	}
	return pc.Formats.ScriptFormat(mode)
}

// cast returns who the new work may use: the Task's choice, otherwise the script mode's cast.
// It is read only when the outline is made; from then on the state's record applies.
func (pc *Context) cast() []string {
	if len(pc.Task.CharacterIDs) > 0 {
		return pc.Task.CharacterIDs
	}
	return pc.scriptFormat(pc.Task.ScriptMode).Cast
}

// maxPanels returns the panel limit of a chapter of this work, from the script mode the state
// records. Reading the state keeps a chapter remade later at the same length as the others.
func (pc *Context) maxPanels() int {
	if pc.Manga == nil {
		return 0
	}
	return pc.scriptFormat(pc.Manga.ScriptMode).MaxPanels
}

// maxPanelsPerPage returns the page limit of this work, from the script mode the state records,
// so every chapter of a work is paginated alike (the kit paginates the whole work at once).
func (pc *Context) maxPanelsPerPage() int {
	if pc.Manga == nil {
		return 0
	}
	return pc.scriptFormat(pc.Manga.ScriptMode).MaxPanelsPerPage
}

// aspectRatio returns the ratio this work's images are generated at: the state's record,
// otherwise the deployment's default. A work made before the ratio was recorded has none, and
// keeps being drawn at the default it was started with.
func (pc *Context) aspectRatio() string {
	if pc.Manga != nil && pc.Manga.AspectRatio != "" {
		return pc.Manga.AspectRatio
	}
	return pc.Layout.AspectRatio
}

// textModel returns the text model used for script generation in this run.
// The Task's choice wins; otherwise it inherits what the state records (the model that wrote this work).
// When both are empty it returns the empty string and the worker's configuration (head of GEMINI_MODELS) is used.
//
// Inheriting it keeps a chapter script remade later from being written by a different model than the other chapters.
func (pc *Context) textModel() string {
	if pc.Task != nil && pc.Task.TextModel != "" {
		return pc.Task.TextModel
	}
	if pc.Manga != nil {
		return pc.Manga.TextModel
	}
	return ""
}

// imageModel returns the model used for image generation in this run, recording it in the state if nothing is recorded yet.
//
// It is recorded because the place where the image model is chosen moved from the script form to
// "Generate panels" on the work's detail page. It is undecided at the script stage and set by the first image generation.
// Without the record, the next chapter's button would go out with no model name and fail with ErrInvalidRequest.
// The resolution rule itself is the same as textModel (the Task's choice → the state's record).
func (pc *Context) imageModel() string {
	model := pc.resolveImageModel()
	if model != "" && pc.Manga != nil && pc.Manga.ImageModel == "" {
		pc.Manga.ImageModel = model
	}
	return model
}

func (pc *Context) resolveImageModel() string {
	if pc.Task != nil && pc.Task.ModelOverride != "" {
		return pc.Task.ModelOverride
	}
	if pc.Manga != nil {
		return pc.Manga.ImageModel
	}
	return ""
}

// styleMode returns the art-style mode used in this run.
// The art style is the look of the whole work, so it reads the state (the value chosen at outline time), not the Task.
// That way the same style is used even for "generate up to the script → generate images later".
//
// Resolving it into the style wording and the negative prompt is done by the prompt implementation
// (Styles in internal/adapters/prompts). The pipeline only carries the name.
func (pc *Context) styleMode() string {
	if pc.Manga == nil {
		return ""
	}
	return pc.Manga.StyleMode
}

// Context is the execution context handed between the pipeline's steps.
// Field promotion through embedding allows flat access such as pc.Task / pc.Manga.
type Context struct {
	State
	Services
}

// panelImageSize returns the resolution panels of this work are drawn at. A keyframe is a
// finished image on its own, not a part composited into a page, so it is drawn at the page size.
//
// The kit draws a keyframe through its panel operation, so an empty size would fall back to the
// kit's panel default (1K), not its page default. The page default is therefore named here.
func (pc *Context) panelImageSize() string {
	if pc.Manga.IsKeyframes() {
		return cmp.Or(pc.Layout.PageImageSize, ports.ImageSize2K)
	}
	return pc.Layout.PanelImageSize
}

// imageOptions returns the options of one panel or page generation in this run, at the given
// resolution. Panels and pages differ only in their size; everything else (the Task's seed and
// edit instructions, the work's model, ratio and style) is the same rule for both.
func (pc *Context) imageOptions(imageSize string) ports.GenerateOptions {
	return ports.GenerateOptions{
		Seed:           pc.Task.Seed,
		EditPrompt:     pc.Task.EditPrompt,
		PromptOverride: pc.Task.PromptOverride,
		Model:          pc.imageModel(),
		AspectRatio:    pc.aspectRatio(),
		ImageSize:      imageSize,
		StyleMode:      pc.styleMode(),
		OutputDir:      pc.OutputDir,
	}
}

// batchOptions returns the options of a batch of panels or pages in this run, at the given
// resolution. Task.ChapterID narrows it to one chapter.
func (pc *Context) batchOptions(imageSize string, skipGenerated bool) ports.BatchOptions {
	return ports.BatchOptions{
		Seed:          pc.Task.Seed,
		Model:         pc.imageModel(),
		AspectRatio:   pc.aspectRatio(),
		ImageSize:     imageSize,
		StyleMode:     pc.styleMode(),
		OutputDir:     pc.OutputDir,
		ChapterID:     pc.Task.ChapterID,
		SkipGenerated: skipGenerated,
		OnRecorded:    pc.saveProgress,
	}
}

// saveProgress saves the state after each panel or page of a batch, so a process that dies
// part-way loses only the images still being drawn and the redelivered task resumes from
// the rest. A failed save is only a warning: the next one carries the same records, and the
// save after the batch still follows. Once ctx is done, Runner.savePartialResults saves.
func (pc *Context) saveProgress(ctx context.Context, manga *comic.MangaState) {
	if ctx.Err() != nil {
		return
	}
	saveCtx, cancel := context.WithTimeout(ctx, partialSaveTimeout)
	defer cancel()
	if _, err := store.Save(saveCtx, pc.Writer, manga, pc.OutputDir); err != nil {
		slog.WarnContext(ctx, "failed to save batch progress", "error", err)
	}
}
