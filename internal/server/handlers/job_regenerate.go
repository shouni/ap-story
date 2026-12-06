package handlers

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/shouni/ap-story/internal/domain"

	"github.com/shouni/go-serve-kit/respond"
)

// JobRegenerate handles POST /jobs/{jobID}/regenerate and enqueues a regeneration command
// (regenerate_chapter_script / generate_design_sheet / regenerate_panel / regenerate_page)
// for the given job. The jobID always comes from the URL path, and job_id in the request body
// is ignored (use POST /jobs to enqueue a new job).
func (h *Handler) JobRegenerate(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		respond.ErrorJSON(w, r, http.StatusMethodNotAllowed, "method not allowed")
		return
	}

	jobID := chi.URLParam(r, "jobID")
	if err := domain.ValidateJobID(jobID); err != nil {
		respond.ErrorJSON(w, r, http.StatusBadRequest, "invalid job id")
		return
	}

	var task domain.Task
	if err := json.NewDecoder(r.Body).Decode(&task); err != nil {
		respond.ErrorJSON(w, r, http.StatusBadRequest, "invalid JSON body")
		return
	}
	task.JobID = jobID
	task.CreatedAt = time.Now().UTC()

	if task.Command == domain.TaskCommandComposeComic {
		respond.ErrorJSON(w, r, http.StatusBadRequest, "compose_comic is not a regenerate command; use POST /jobs instead")
		return
	}

	if task.Command == domain.TaskCommandComposeKeyframes || task.Command == domain.TaskCommandComposeComicScript {
		respond.ErrorJSON(w, r, http.StatusBadRequest, fmt.Sprintf("%s is not a regenerate command; use POST /jobs instead", task.Command))
		return
	}

	if task.Command == domain.TaskCommandDuplicateComic {
		// A copy is a new job with its own ID; sent here it would overwrite the work it names.
		respond.ErrorJSON(w, r, http.StatusBadRequest, "duplicate_comic is not a regenerate command; use POST /jobs/{jobID}/duplicate instead")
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

	if !h.commandFitsTheWork(w, r, task) {
		return
	}

	h.enqueueAndRespond(w, r, task)
}

// commandFitsTheWork refuses a command the work cannot run, before it is queued: a keyframe set
// has no pages and no generated script, so regenerate_page and regenerate_chapter_script would
// only fail on the worker (go-comic-kit refuses both with ErrInvalidRequest) after a Cloud Tasks
// round trip, leaving a failed job and a Slack notice behind. It reads the state only for those
// two commands, and only a state it can read decides: a missing or unreadable one is left to the
// worker, as before this check existed. It writes the response and returns false when the
// command is refused.
func (h *Handler) commandFitsTheWork(w http.ResponseWriter, r *http.Request, task domain.Task) bool {
	switch task.Command {
	case domain.TaskCommandRegeneratePage, domain.TaskCommandRegenerateChapterScript, domain.TaskCommandReletterPages:
	default:
		return true
	}
	state, err := h.repository.GetState(r.Context(), task.JobID)
	if err != nil {
		if !errors.Is(err, domain.ErrStateNotFound) {
			slog.WarnContext(r.Context(), "could not read the state to check the command; leaving it to the worker",
				"job_id", task.JobID, "command", task.Command, "error", err)
		}
		return true
	}
	if state.IsKeyframes() {
		respond.ErrorJSON(w, r, http.StatusBadRequest, fmt.Sprintf("キーフレームにはページも台本もないため %s は使えません（コマは regenerate_panel で作り直してください）", task.Command))
		return false
	}
	if task.Command == domain.TaskCommandReletterPages && !state.LaysOutPages() {
		// On a model-composed work every page would be an image generation.
		respond.ErrorJSON(w, r, http.StatusBadRequest, "reletter_pages はページをコードで組む作品（page_composition: layout）だけで使えます（ほかの作品は regenerate_page で合成し直してください）")
		return false
	}
	if state.IsProvidedScript() && task.Command == domain.TaskCommandRegenerateChapterScript {
		// A generated chapter would replace the caller's panels, page breaks and layouts.
		respond.ErrorJSON(w, r, http.StatusBadRequest, "持ち込み台本の作品では台本を生成し直せません（セリフは PUT /jobs/{jobID}/script で直してください）")
		return false
	}
	return true
}
