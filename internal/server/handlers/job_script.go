package handlers

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"time"

	"github.com/go-chi/chi/v5"
	characterkit "github.com/shouni/go-character-kit/character"
	kitcomic "github.com/shouni/go-comic-kit/comic"
	kitports "github.com/shouni/go-comic-kit/ports"

	"github.com/shouni/ap-story/internal/adapters/prompts"
	"github.com/shouni/ap-story/internal/domain"

	"github.com/shouni/go-serve-kit/respond"
)

// JobScript handles GET /jobs/{jobID}/script and returns only the editable part of the script
// (the chapter headings and each panel's dialogue).
//
// The whole state is available from GET /jobs/{jobID}, but that includes the generation records and
// the assembled prompts and exceeds 100KB. It is heavy to read through for proofreading, and
// it is not in a shape that can be edited and sent back.
func (h *Handler) JobScript(w http.ResponseWriter, r *http.Request) {
	jobID := chi.URLParam(r, "jobID")
	if err := domain.ValidateJobID(jobID); err != nil {
		respond.ErrorJSON(w, r, http.StatusBadRequest, "invalid job id")
		return
	}

	state, err := h.repository.GetState(r.Context(), jobID)
	if err != nil {
		writeStateError(w, r, jobID, err)
		return
	}

	respond.JSON(w, r, http.StatusOK, domain.NewScriptDraft(state))
}

// JobScriptUpdate handles PUT /jobs/{jobID}/script and applies the dialogue of the submitted script
// to the state. Only the dialogue is applied; the panel structure cannot be moved
// (see domain.ScriptDraft.ApplyTo).
//
// Saving leaves the page images as they were. The image model draws the dialogue in at page
// composition, so putting the fixed text into the art requires recomposing the affected pages.
// Their page numbers are returned as affected_pages to tell the caller that saving is not
// the end of it.
func (h *Handler) JobScriptUpdate(w http.ResponseWriter, r *http.Request) {
	jobID := chi.URLParam(r, "jobID")
	if err := domain.ValidateJobID(jobID); err != nil {
		respond.ErrorJSON(w, r, http.StatusBadRequest, "invalid job id")
		return
	}

	var draft domain.ScriptDraft
	if err := json.NewDecoder(r.Body).Decode(&draft); err != nil {
		respond.ErrorJSON(w, r, http.StatusBadRequest, "invalid JSON body")
		return
	}

	// When a generation job and an edit run at the same time, the state is "always overwrite, always latest",
	// so the later write wins and the loser's changes vanish without a trace. go-comic-kit's store has no
	// entry for conditional writes (GCS's ifGenerationMatch), so refusing requests likely to overlap
	// here is the only defence.
	if err := h.rejectWhileJobIsRunning(r, jobID); err != nil {
		respond.ErrorJSON(w, r, http.StatusConflict, err.Error())
		return
	}

	state, err := h.repository.GetState(r.Context(), jobID)
	if err != nil {
		writeStateError(w, r, jobID, err)
		return
	}

	before := domain.NewScriptDraft(state)
	if err := draft.ApplyTo(state, knownSpeaker(h.roster())); err != nil {
		respond.ErrorJSON(w, r, http.StatusBadRequest, err.Error())
		return
	}

	after := domain.NewScriptDraft(state)
	change := domain.DiffScripts(before, after)
	replanned := replanFeaturePages(state, change.MovedFeatures)
	if replanned != nil {
		// A replanned page has to be composed again like a page with fixed lines: on a work
		// laid out in code that is the free relettering below, otherwise the caller's call.
		for _, page := range replanned.Pages {
			if !slices.Contains(change.AffectedPages, page) {
				change.AffectedPages = append(change.AffectedPages, page)
			}
		}
		slices.Sort(change.AffectedPages)
	}

	// If nothing changed, nothing is written. Overwriting the state on every save would open the window
	// for a race with a running job for a request that changes nothing.
	if change.ChangedLines > 0 || len(change.MovedFeatures) > 0 {
		if err := h.repository.SaveState(r.Context(), jobID, state); err != nil {
			respond.ServerErrorJSON(w, r, http.StatusInternalServerError, err, "failed to save comic script", "job_id", jobID)
			return
		}
	}

	respond.JSON(w, r, http.StatusOK, scriptUpdateResponse{
		JobID:        jobID,
		ScriptChange: change,
		Script:       after,
		Layout:       replanned,
		Relettering:  h.reletterAfterEdit(r, jobID, state, change),
	})
}

// relettering reports the re-lettering a script edit started on a work laid out in code.
type relettering struct {
	// Pages are the composed pages being lettered again (reletter_pages, queued on the work's
	// job ID; poll GET /jobs/{jobID}).
	Pages []int `json:"pages"`
	// Error is set when the job could not be queued; the script is saved either way, and
	// reletter_pages can be sent through POST /jobs/{jobID}/regenerate.
	Error string `json:"error,omitempty"`
}

// reletterAfterEdit queues reletter_pages for the composed pages an edit changed, on a work
// whose pages are laid out in code. There it costs no image generation, so the edit reaches
// the pages without anyone asking; on a model-composed work each page is a paid generation and
// stays the caller's call (affected_pages). Returns nil when nothing was started.
func (h *Handler) reletterAfterEdit(r *http.Request, jobID string, state *kitcomic.MangaState, change domain.ScriptChange) *relettering {
	if !state.LaysOutPages() || len(change.AffectedPages) == 0 {
		return nil
	}
	var pages []int
	for _, page := range change.AffectedPages {
		if artifact := state.PageArtifactByNumber(page); artifact != nil && artifact.Generation != nil {
			pages = append(pages, page)
		}
	}
	if len(pages) == 0 {
		return nil
	}
	task := domain.Task{
		Command:   domain.TaskCommandReletterPages,
		JobID:     jobID,
		CreatedAt: time.Now().UTC(),
		Pages:     pages,
	}
	h.recordQueuedStatus(r, task)
	if err := h.taskQueue.Enqueue(r.Context(), task); err != nil {
		slog.ErrorContext(r.Context(), "failed to queue relettering after a script edit", "job_id", jobID, "pages", pages, "error", err)
		return &relettering{Pages: pages, Error: "再写植ジョブを投入できませんでした（POST /jobs/{jobID}/regenerate で reletter_pages を送り直してください）"}
	}
	return &relettering{Pages: pages}
}

// scriptUpdateResponse is the result of a script update.
type scriptUpdateResponse struct {
	JobID string `json:"job_id"`
	domain.ScriptChange
	// Script is the script after saving. Normalisation such as removing empty lines applies, so it
	// is not necessarily identical to what was sent.
	Script domain.ScriptDraft `json:"script"`
	// Layout is set when a moved feature mark had its pages planned again.
	Layout *layoutReplan `json:"layout,omitempty"`
	// Relettering is set when the edit queued reletter_pages (a work laid out in code).
	Relettering *relettering `json:"relettering,omitempty"`
}

// layoutReplan reports the pages planned again because their feature (大ゴマ) mark moved.
type layoutReplan struct {
	// Pages are the pages whose recorded layout was replaced.
	Pages []int `json:"pages"`
	// RedrawPanels are the drawn panels whose slot now wants another ratio than the one they
	// were drawn at. They keep their image (center-cropped into the new slot) until
	// regenerate_panel draws them again, which is a paid generation and the caller's call.
	RedrawPanels []panelRedraw `json:"redraw_panels,omitempty"`
	// SqueezedFeatures are marked panels that still share a tier: a 3:4 page has room for one
	// full-width tier, so a second mark, or a mark that would leave another panel alone in a
	// tier, cannot be honoured.
	SqueezedFeatures []string `json:"squeezed_features,omitempty"`
}

// panelRedraw is one drawn panel whose slot changed shape.
type panelRedraw struct {
	PanelID string `json:"panel_id"`
	// DrawnAt is the ratio its current image was drawn at; SlotRatio is the one its slot wants.
	DrawnAt   string `json:"drawn_at"`
	SlotRatio string `json:"slot_ratio"`
}

// replanFeaturePages plans again every page holding a panel whose feature mark moved, the way
// the chapter script planned it, and records the result on state. Recorded layouts are never
// replanned otherwise, so without this a moved mark would change nothing on the page.
// Returns nil when no mark moved.
func replanFeaturePages(state *kitcomic.MangaState, moved []string) *layoutReplan {
	if len(moved) == 0 || state.IsKeyframes() {
		return nil
	}
	pages := map[int]bool{}
	for _, id := range moved {
		if panel := state.PanelByID(id); panel != nil && panel.Page > 0 {
			pages[panel.Page] = true
		}
	}
	out := &layoutReplan{}
	for page := range pages {
		planned, ok := kitports.PlanPageLayout(state, prompts.PanelWeigher{}, page)
		if !ok {
			continue
		}
		state.SetPageLayout(planned)
		out.Pages = append(out.Pages, page)
	}
	if len(out.Pages) == 0 {
		return nil
	}
	slices.Sort(out.Pages)
	pageRatio := state.AspectRatio
	if pageRatio == "" {
		pageRatio = kitports.DefaultAspectRatio
	}
	for _, page := range out.Pages {
		for _, panel := range state.PanelsForPage(page) {
			if panel.Generation == nil {
				continue
			}
			drawn := panel.Generation.AspectRatio
			if drawn == "" {
				drawn = pageRatio // recorded before the request's ratio was kept: drawn at the page's
			}
			want, ok := kitports.SlotAspectRatio(state, panel.ID, pageRatio)
			if ok && want != drawn {
				out.RedrawPanels = append(out.RedrawPanels, panelRedraw{PanelID: panel.ID, DrawnAt: drawn, SlotRatio: want})
			}
		}
	}
	out.SqueezedFeatures = state.SqueezedFeatures()
	return out
}

// knownSpeaker reports whether a speaker ID is a registered character in chars. It takes one
// roster for the whole script, so every line of one edit is checked against the same definitions.
func knownSpeaker(chars *characterkit.Characters) func(string) bool {
	return func(id string) bool {
		if chars == nil {
			return true
		}
		return chars.GetCharacter(id) != nil
	}
}

// rejectWhileJobIsRunning refuses edits while the target job is running.
//
// When no status is recorded (jobStatus unset, or a work made before status recording) it
// lets the request through. Stopping edits because the status cannot be followed would leave old
// works with no record unfixable forever.
func (h *Handler) rejectWhileJobIsRunning(r *http.Request, jobID string) error {
	if h.jobInFlight(r, jobID) {
		return errors.New("生成ジョブの実行中は台本を編集できません（完了してから保存し直してください）")
	}
	return nil
}

// jobInFlight reports whether the job is queued or running. "Cannot tell" is false, for the
// reason given on rejectWhileJobIsRunning.
func (h *Handler) jobInFlight(r *http.Request, jobID string) bool {
	if h.jobStatus == nil {
		return false
	}
	status, err := h.jobStatus.Get(r.Context(), jobID)
	if err != nil {
		return false
	}
	return status.State == domain.JobStateQueued || status.State == domain.JobStateRunning
}
