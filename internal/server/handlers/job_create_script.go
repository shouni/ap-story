package handlers

import (
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/shouni/go-serve-kit/respond"

	"github.com/shouni/ap-story/internal/domain"
)

// comicScriptRequest is the JSON body of POST /jobs (command=compose_comic_script): a comic
// script the caller wrote whole, layout included. It has no form; the caller is an agent (the
// MCP server) that writes the script itself.
type comicScriptRequest struct {
	Title       string `json:"title"`
	Description string `json:"description"`
	// Script is the chapters → pages → tiers → panels (domain.ComicScript).
	Script *domain.ComicScript `json:"script"`
	// CharacterIDs is the cast. Empty means every registered character.
	CharacterIDs []string `json:"character_ids"`
	Lang         string   `json:"lang"`
	// AspectRatio is the page ratio (one of domain.ComicAspectRatios). Empty means the
	// deployment's default.
	AspectRatio string `json:"aspect_ratio"`
	StyleMode   string `json:"style_mode"`
	// ImageModel draws the panels. Empty means the head of IMAGE_MODELS.
	ImageModel string `json:"image_model"`
	// PageComposition is "layout" (the default: laid out and lettered in code) or "model".
	PageComposition string `json:"page_composition"`
	// StopAfterScript ends the job after the import, so the script can be checked on the
	// detail page before any image is paid for; render_comic draws the rest.
	StopAfterScript bool `json:"stop_after_script"`
	// SourceText is an optional manuscript, kept as a record so GET /jobs/{jobID}/panels can
	// number sung lines. Nothing reads it to make the work.
	SourceText string `json:"source_text"`
}

// createComicScriptJSON enqueues a compose_comic_script job from a JSON body (POST /jobs). The
// server mints a new job ID.
func (h *Handler) createComicScriptJSON(w http.ResponseWriter, r *http.Request) {
	var req comicScriptRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		respond.ErrorJSON(w, r, http.StatusBadRequest, "invalid JSON body")
		return
	}

	task, err := h.newComicScriptTask(req)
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

// newComicScriptTask mints a job ID and builds the compose_comic_script Task. The image model is
// filled in here, as for every other submission, so the state records what drew the work.
func (h *Handler) newComicScriptTask(req comicScriptRequest) (domain.Task, error) {
	jobID, err := domain.NewJobID()
	if err != nil {
		return domain.Task{}, err
	}
	return domain.Task{
		Command:         domain.TaskCommandComposeComicScript,
		JobID:           jobID,
		CreatedAt:       time.Now().UTC(),
		Title:           strings.TrimSpace(req.Title),
		Description:     strings.TrimSpace(req.Description),
		Script:          req.Script,
		CharacterIDs:    trimmedIDs(req.CharacterIDs),
		Lang:            strings.TrimSpace(req.Lang),
		AspectRatio:     strings.TrimSpace(req.AspectRatio),
		StyleMode:       strings.TrimSpace(req.StyleMode),
		ModelOverride:   firstIfEmpty(strings.TrimSpace(req.ImageModel), h.imageModels),
		PageComposition: strings.TrimSpace(req.PageComposition),
		StopAfterScript: req.StopAfterScript,
		SourceText:      req.SourceText,
	}, nil
}

// validateScriptCast checks that the cast and every character the script names (in a panel or
// as a speaker) are registered, and that none is outside the cast.
//
// go-comic-kit would demote an unknown panel character to an unreferenced background figure and
// turn an unknown speaker's line into narration: for a script the caller wrote, a typo turned into
// the wrong person on the page. The error names the panel so the script can be fixed first.
func (h *Handler) validateScriptCast(task domain.Task) error {
	chars := h.roster()
	for _, id := range task.CharacterIDs {
		if chars.GetCharacter(id) == nil {
			return fmt.Errorf("指定されたキャラクターが登録されていません: %s", id)
		}
	}
	for _, id := range task.Script.CharacterIDs() {
		if chars.GetCharacter(id) == nil {
			return fmt.Errorf("台本のキャラクターが登録されていません: %s", id)
		}
		if len(task.CharacterIDs) > 0 && !slices.Contains(task.CharacterIDs, id) {
			return fmt.Errorf("台本のキャラクターが character_ids にありません: %s", id)
		}
	}
	return nil
}
