package builder

import (
	"context"
	"fmt"
	"sync"

	characterkit "github.com/shouni/go-character-kit/character"
	"github.com/shouni/go-comic-kit/ports"
	"github.com/shouni/go-comic-kit/workflow"
	"github.com/shouni/go-http-kit/httpkit"
	"github.com/shouni/go-remote-io/remoteio"

	"github.com/shouni/ap-story/assets"
	"github.com/shouni/ap-story/internal/adapters"
	"github.com/shouni/ap-story/internal/adapters/prompts"
	"github.com/shouni/ap-story/internal/config"
	"github.com/shouni/ap-story/internal/pipeline"
)

// scriptFormats hands the pipeline each script mode's format from the same templates the kit's
// prompts are built from. The two must come from one load: a format read from another copy of the
// templates could cap a chapter at four panels while the prompt asks for eight.
type scriptFormats struct {
	prompts *prompts.ScriptPrompts
}

func (f scriptFormats) ScriptFormat(mode string) pipeline.ScriptFormat {
	info := f.prompts.ModeInfo(mode)
	return pipeline.ScriptFormat{Cast: info.Cast, MaxChapters: info.MaxChapters, MaxPanels: info.MaxPanels, MaxPanelsPerPage: info.MaxPanelsPerPage}
}

// buildOperations assembles every go-comic-kit operation (chapters, chapter script, design sheet,
// panels, pages) and returns the script modes' formats alongside. The AI client uses Vertex AI so
// that GCS URIs can be referenced directly, avoiding the cost of File API uploads.
//
// What it returns is a source rather than the operations themselves: go-comic-kit binds one
// character roster into every operation, and characters.json is reloaded while the service runs
// (see rosterOperations). The kit (its AI call guard and generators) is built once here and shared
// by every roster; the first set of operations is built here too, so a misconfiguration still
// stops startup.
func buildOperations(
	ctx context.Context,
	cfg *config.Config,
	store remoteio.Store,
	downloader httpkit.Streamer,
	characters *characterkit.Live,
) (pipeline.OperationsSource, pipeline.ScriptFormats, error) {
	aiClient, err := adapters.NewVertexAIAdapter(ctx, cfg.GCP)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to initialize Vertex AI adapter: %w", err)
	}

	scriptPrompts, err := prompts.NewScriptPrompts()
	if err != nil {
		return nil, nil, fmt.Errorf("failed to initialize ap-story script prompts: %w", err)
	}

	styles, err := prompts.NewStyles()
	if err != nil {
		return nil, nil, fmt.Errorf("failed to initialize ap-story styles: %w", err)
	}

	kit, err := workflow.NewKit(workflow.Args{
		Config:              cfg.AI.KitConfig(),
		Downloader:          downloader,
		Reader:              store,
		Writer:              store,
		AIClient:            aiClient,
		OutlinePrompt:       scriptPrompts,
		ChapterScriptPrompt: scriptPrompts,
		DesignSheetPrompt:   prompts.DesignPrompt{Styles: styles},
		PanelPrompt:         prompts.PanelPrompt{Styles: styles},
		PagePrompt:          prompts.PagePrompt{Styles: styles},
		// The kit plans a generated chapter's page layouts before its panels are drawn, so
		// each panel is drawn at its slot's shape; the weights are this service's vocabulary.
		PanelWeigher: prompts.PanelWeigher{},
		// Pages laid out in code (page_composition "layout") are lettered with it; a font that
		// does not parse stops startup here rather than failing a job.
		LetteringFont: assets.LetteringFont,
	})
	if err != nil {
		return nil, nil, fmt.Errorf("failed to initialize go-comic-kit: %w", err)
	}

	source := &rosterOperations{roster: characters, build: kit.Operations}
	if _, err := source.Operations(); err != nil {
		return nil, nil, fmt.Errorf("failed to initialize go-comic-kit operations: %w", err)
	}

	return source.Operations, scriptFormats{prompts: scriptPrompts}, nil
}

// rosterOperations hands out go-comic-kit operations built for the current character roster.
//
// go-comic-kit binds the roster into each set of operations, so picking up a reloaded
// characters.json means building the operations again. They are rebuilt only when the roster
// actually changed (Live keeps the same pointer for unchanged bytes), and a run takes one set at
// its start (pipeline.OperationsSource), so a job already running finishes on the roster it
// started with. Every set is built from one workflow.Kit, so a job on the old set and one on the
// new set share one call guard: AI calls stay spaced (RATE_INTERVAL) and identical calls collapse
// across a reload.
type rosterOperations struct {
	roster *characterkit.Live
	build  func(*characterkit.Characters) (*ports.Operations, error)

	mu    sync.Mutex
	chars *characterkit.Characters // the roster ops was built for
	ops   *ports.Operations
}

// Operations returns the operations for the roster as of now, building them when the roster has
// changed since the last call.
func (r *rosterOperations) Operations() (*ports.Operations, error) {
	chars := r.roster.Current()
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.ops != nil && r.chars == chars {
		return r.ops, nil
	}
	ops, err := r.build(chars)
	if err != nil {
		return nil, fmt.Errorf("failed to build go-comic-kit operations for the current roster: %w", err)
	}
	r.chars, r.ops = chars, ops
	return ops, nil
}
