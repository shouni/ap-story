package handlers

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/shouni/ap-story/internal/adapters/prompts"
	"github.com/shouni/ap-story/internal/domain"
	kitports "github.com/shouni/go-comic-kit/ports"

	"github.com/shouni/go-serve-kit/respond"
)

// composeComicRequest is the JSON body of POST /jobs (command=compose_comic).
// The form shares the same input fields.
type composeComicRequest struct {
	SourceURL  string `json:"source_url"`
	SourceText string `json:"source_text"`
	ScriptMode string `json:"script_mode"`
	StyleMode  string `json:"style_mode"`
	// TextModel / ImageModel are the models used for script generation and image generation.
	// When omitted, they are filled with the default models (the heads of GEMINI_MODELS / IMAGE_MODELS).
	TextModel  string `json:"text_model"`
	ImageModel string `json:"image_model"`
	// With StopAfterScript it stops after the script. It is for checking the content before
	// moving on to image generation; the rest is done with render_comic.
	StopAfterScript bool `json:"stop_after_script"`
	// Lang is the language the dialogue is written and lettered in (ja / en). Empty means Japanese.
	Lang string `json:"lang"`
	// AspectRatio is the ratio of the work's panels and pages. Empty means the deployment's default.
	AspectRatio string `json:"aspect_ratio"`
	// CharacterIDs are the only characters the script may use. Empty means the script mode's own
	// cast, or every character when the mode declares none.
	CharacterIDs []string `json:"character_ids"`
	// PageComposition is how the pages are composed: "layout" (the default, laid out and lettered
	// in code, no AI call) or "model" (the image model draws the page and its lettering).
	PageComposition string `json:"page_composition"`
	// PanelCount is the exact number of panels per chapter. 0 lets the script decide within the
	// script mode's max_panels; more than that is refused.
	PanelCount int `json:"panel_count"`
}

// enqueueResponse is the shared response of the enqueue endpoints.
type enqueueResponse struct {
	Status string `json:"status"`
	JobID  string `json:"job_id"`
}

// newComposeTask mints a job ID from the compose_comic input and builds the Task.
// It is the core logic shared by the JSON API and the web form; only the response format differs per caller.
//
// An unspecified model is filled with the default model (the head of the list). It is not left to the
// worker's configuration for the same reason as the aspect ratio (see DefaultDesignSheetAspectRatio). Filled in,
// the state always records which model made the work, and a chapter remake or later image generation can
// inherit the same model. Passed through empty, that work alone would lose its provenance.
func (h *Handler) newComposeTask(req composeComicRequest) (domain.Task, error) {
	jobID, err := domain.NewJobID()
	if err != nil {
		return domain.Task{}, err
	}

	task := domain.Task{
		Command:         domain.TaskCommandComposeComic,
		JobID:           jobID,
		CreatedAt:       time.Now().UTC(),
		SourceURL:       req.SourceURL,
		SourceText:      req.SourceText,
		ScriptMode:      req.ScriptMode,
		StyleMode:       req.StyleMode,
		TextModel:       firstIfEmpty(req.TextModel, h.geminiModels),
		ModelOverride:   firstIfEmpty(req.ImageModel, h.imageModels),
		StopAfterScript: req.StopAfterScript,
		Lang:            strings.TrimSpace(req.Lang),
		AspectRatio:     strings.TrimSpace(req.AspectRatio),
		CharacterIDs:    trimmedIDs(req.CharacterIDs),
		PageComposition: strings.TrimSpace(req.PageComposition),
		PanelCount:      req.PanelCount,
	}
	return task, nil
}

// validateChoices checks that the model and prompt-mode choices on the Task fall within the
// allowlist. A browser is restricted to the <select> options, but the JSON API can send
// any string, so they are rejected here before enqueue.
//
// Each command uses different fields, so an empty field passes through as "not specified".
// Every enqueue path (compose / design-sheet / regenerate) goes through this one. Splitting it would
// leave one path unvalidated the next time a command is added (which is exactly what had happened).
//
// Whether a mode really exists (its template) and empty model names are also validated on the worker, but
// that fails only after a Cloud Tasks round trip, so the answer is returned here before sending.
func (h *Handler) validateChoices(task domain.Task) error {
	for _, choice := range []struct {
		kind    string
		value   string
		allowed []string
	}{
		{"台本モード", task.ScriptMode, modeNames(h.scriptModes)},
		{"スタイルモード", task.StyleMode, modeNames(h.styleModes)},
		{"テキストモデル", task.TextModel, h.geminiModels},
		{"画像モデル", task.ModelOverride, h.imageModels},
	} {
		if err := validateAllowed(choice.kind, choice.value, choice.allowed); err != nil {
			return err
		}
	}
	if err := h.validatePanelCount(task); err != nil {
		return err
	}
	return h.validateCast(task)
}

// validatePanelCount refuses a panel count above the script mode's max_panels (or go-comic-kit's
// default chapter limit for a mode that declares none) before the job is queued: the worker would
// refuse it only after the outline had been paid for.
func (h *Handler) validatePanelCount(task domain.Task) error {
	if task.PanelCount <= 0 {
		return nil
	}
	limit := kitports.DefaultMaxPanelsPerChapter
	for _, mode := range h.scriptModes {
		if mode.Name == task.ScriptMode && mode.MaxPanels > 0 {
			limit = mode.MaxPanels
		}
	}
	if task.ScriptMode == "" {
		for _, mode := range h.scriptModes {
			if mode.Name == "default" && mode.MaxPanels > 0 {
				limit = mode.MaxPanels
			}
		}
	}
	if task.PanelCount > limit {
		return fmt.Errorf("コマ数は %d までです（台本モードの上限）", limit)
	}
	return nil
}

// validateCast checks that everyone a new comic is limited to is a registered character:
// the cast the caller named, or the script mode's own when the caller named none.
//
// The worker would refuse an unregistered ID too, but only after the job has been accepted, and
// the mode's cast is not something the caller typed. characters.json is replaced without a
// deploy, so a mode can outlive a character it was written for; the form should say so, not a
// failed job.
func (h *Handler) validateCast(task domain.Task) error {
	if task.Command == domain.TaskCommandComposeKeyframes {
		return h.validateKeyframeCast(task)
	}
	if task.Command == domain.TaskCommandComposeComicScript {
		return h.validateScriptCast(task)
	}
	if task.Command != domain.TaskCommandComposeComic {
		return nil
	}
	cast, source := task.CharacterIDs, "指定された"
	if len(cast) == 0 {
		cast, source = h.scriptModeCast(task.ScriptMode), "台本モードが使う"
	}
	chars := h.roster()
	for _, id := range cast {
		if chars.GetCharacter(id) == nil {
			return fmt.Errorf("%sキャラクターが登録されていません: %s", source, id)
		}
	}
	return nil
}

// scriptModeCast returns the cast the given script mode declares. The empty name is the default mode.
func (h *Handler) scriptModeCast(mode string) []string {
	if mode == "" {
		mode = prompts.ModeDefault
	}
	for _, info := range h.scriptModes {
		if info.Name == mode {
			return info.Cast
		}
	}
	return nil
}

// trimmedIDs drops blank entries and surrounding spaces, so that an empty form field or a
// trailing comma does not become a character with no name.
func trimmedIDs(ids []string) []string {
	var out []string
	for _, id := range ids {
		if id = strings.TrimSpace(id); id != "" {
			out = append(out, id)
		}
	}
	return out
}

// JobCreate enqueues a new job (POST /jobs).
//
// There is one entry point, split by the shape of the body and the command. JSON is for machines (the MCP
// server) and the form is for the screen; for both, command compose_comic (the default) makes a comic job
// and generate_design_sheet a design-sheet job. compose_keyframes (a cut list) is JSON only. Only reading and the response shape differ; minting, validation and enqueueing share one path.
func (h *Handler) JobCreate(w http.ResponseWriter, r *http.Request) {
	if isJSONBody(r) {
		h.createJobJSON(w, r)
		return
	}
	h.createJobForm(w, r)
}

// createJobJSON looks at the JSON body's command and dispatches to a comic or a design sheet.
//
// The body can be read only once, so it peeks at command and then has the same bytes read again.
func (h *Handler) createJobJSON(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxCreateJobBody))
	if err != nil {
		respond.ErrorJSON(w, r, http.StatusBadRequest, "invalid JSON body")
		return
	}
	var head struct {
		Command domain.TaskCommand `json:"command"`
	}
	if err := json.Unmarshal(body, &head); err != nil {
		respond.ErrorJSON(w, r, http.StatusBadRequest, "invalid JSON body")
		return
	}
	r.Body = io.NopCloser(bytes.NewReader(body))
	switch head.Command {
	case "", domain.TaskCommandComposeComic:
		h.createComicJSON(w, r)
	case domain.TaskCommandGenerateDesignSheet:
		h.createDesignSheetJSON(w, r)
	case domain.TaskCommandComposeKeyframes:
		h.createKeyframesJSON(w, r)
	case domain.TaskCommandComposeComicScript:
		h.createComicScriptJSON(w, r)
	default:
		respond.ErrorJSON(w, r, http.StatusBadRequest, fmt.Sprintf("command は %s / %s / %s / %s のいずれかです",
			domain.TaskCommandComposeComic, domain.TaskCommandGenerateDesignSheet, domain.TaskCommandComposeKeyframes,
			domain.TaskCommandComposeComicScript))
	}
}

// createJobForm looks at the form's command and dispatches to a comic or a design sheet.
func (h *Handler) createJobForm(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "invalid form", http.StatusBadRequest)
		return
	}
	switch command := domain.TaskCommand(strings.TrimSpace(r.PostFormValue("command"))); command {
	case "", domain.TaskCommandComposeComic:
		h.createComicForm(w, r)
	case domain.TaskCommandGenerateDesignSheet:
		h.createDesignSheetForm(w, r)
	default:
		http.Error(w, fmt.Sprintf("command は %s / %s のいずれかです",
			domain.TaskCommandComposeComic, domain.TaskCommandGenerateDesignSheet), http.StatusBadRequest)
	}
}

// maxCreateJobBody is the limit on the JSON body of POST /jobs. Most input is short strings and
// choices; a provided script (compose_comic_script) is the large one, at most
// domain.MaxScriptPanels panels of a few hundred bytes each. The body becomes the Cloud Tasks
// payload, whose limit is 1 MB, so this stays well under it.
const maxCreateJobBody = 512 << 10

// isJSONBody decides from Content-Type whether the body is JSON.
func isJSONBody(r *http.Request) bool {
	return strings.Contains(strings.ToLower(r.Header.Get("Content-Type")), "application/json")
}

// createComicJSON enqueues a compose_comic job from a JSON body (POST /jobs).
// The server mints a new jobID and returns it in the response.
func (h *Handler) createComicJSON(w http.ResponseWriter, r *http.Request) {
	var req composeComicRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		respond.ErrorJSON(w, r, http.StatusBadRequest, "invalid JSON body")
		return
	}

	task, err := h.newComposeTask(req)
	if err != nil {
		respond.ServerErrorJSON(w, r, http.StatusInternalServerError, err, "failed to generate job id")
		return
	}

	if err := task.ValidateSubmission(); err != nil {
		respond.ErrorJSON(w, r, http.StatusBadRequest, err.Error())
		return
	}

	if err := h.validateChoices(task); err != nil {
		respond.ErrorJSON(w, r, http.StatusBadRequest, err.Error())
		return
	}

	h.enqueueAndRespond(w, r, task)
}

// enqueueAndRespond enqueues the Task and, on success, returns 202 Accepted with the jobID.
func (h *Handler) enqueueAndRespond(w http.ResponseWriter, r *http.Request, task domain.Task) {
	// Write the status first. The worker reads the status before the delivered task, so in the reverse order
	// it would read the previous succeeded and the enqueue would be silently dropped (see recordQueuedStatus).
	h.recordQueuedStatus(r, task)
	if err := h.taskQueue.Enqueue(r.Context(), task); err != nil {
		respond.ServerErrorJSON(w, r, http.StatusInternalServerError, err, "failed to enqueue task", "job_id", task.JobID, "command", task.Command)
		return
	}

	// Location is where to poll for progress. The next URL to call is known without reading the body.
	w.Header().Set("Location", "/jobs/"+task.JobID)
	respond.JSON(w, r, http.StatusAccepted, enqueueResponse{Status: "queued", JobID: task.JobID})
}
