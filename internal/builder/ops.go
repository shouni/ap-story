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
	return pipeline.ScriptFormat{Cast: info.Cast, MaxChapters: info.MaxChapters, MaxPanels: info.MaxPanels}
}

// buildOperations assembles every go-comic-kit operation (chapters, chapter script, design sheet,
// panels, pages) with workflow.New, and returns the script modes' formats alongside. The AI client uses Vertex AI so that GCS URIs can be
// referenced directly, avoiding the cost of File API uploads.
//
// What it returns is a source rather than the operations themselves: workflow.New binds one
// character roster into every operation, and characters.json is reloaded while the service runs
// (see rosterOperations). The first set is built here, so a misconfiguration still stops startup.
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

	source := &rosterOperations{
		roster: characters,
		build: func(chars *characterkit.Characters) (*ports.Operations, error) {
			return workflow.New(workflow.Args{
				Config:              cfg.AI.KitConfig(),
				Downloader:          downloader,
				Reader:              store,
				Writer:              store,
				AIClient:            aiClient,
				Characters:          chars,
				OutlinePrompt:       scriptPrompts,
				ChapterScriptPrompt: scriptPrompts,
				DesignSheetPrompt:   prompts.DesignPrompt{Styles: styles},
				PanelPrompt:         prompts.PanelPrompt{Styles: styles},
				PagePrompt:          prompts.PagePrompt{Styles: styles},
			})
		},
	}
	if _, err := source.Operations(); err != nil {
		return nil, nil, fmt.Errorf("failed to initialize go-comic-kit operations: %w", err)
	}

	return source.Operations, scriptFormats{prompts: scriptPrompts}, nil
}

// rosterOperations hands out go-comic-kit operations built for the current character roster.
//
// go-comic-kit takes the roster once, in workflow.New, so picking up a reloaded characters.json
// means building the operations again. They are rebuilt only when the roster actually changed
// (Live keeps the same pointer for unchanged bytes), and a run takes one set at its start
// (pipeline.OperationsSource), so a job already running finishes on the roster it started with.
//
// A rebuild starts a new call guard: go-comic-kit spaces AI calls (RATE_INTERVAL) and collapses
// duplicate calls per set of operations, so for the moment after a reload, a job still running on
// the old set and a new job on the new one are not spaced against each other. Reloads follow a
// hand edit of characters.json, so this is rare and short; keeping one guard across rebuilds
// would need go-comic-kit to accept the roster per call.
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
