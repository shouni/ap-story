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

// keyframesRequest is the JSON body of POST /jobs (command=compose_keyframes): a cut list to be
// drawn as one standalone still per cut. It has no form; the caller is a machine (the MCP
// server for a video pipeline).
type keyframesRequest struct {
	Title string               `json:"title"`
	Cuts  []domain.KeyframeCut `json:"cuts"`
	// CharacterIDs is the cast: the characters the cuts may draw with their reference images.
	// Empty means every registered character.
	CharacterIDs []string `json:"character_ids"`
	// AspectRatio is one of domain.KeyframeAspectRatios. Empty means 16:9.
	AspectRatio string `json:"aspect_ratio"`
	StyleMode   string `json:"style_mode"`
	// ImageModel draws the stills. Empty means the head of IMAGE_MODELS.
	ImageModel string `json:"image_model"`
	// Seed applies to every cut. Empty lets each cut resolve its own (and records it).
	Seed *int64 `json:"seed,omitempty"`
}

// createKeyframesJSON enqueues a compose_keyframes job from a JSON body (POST /jobs). The
// server mints a new job ID.
func (h *Handler) createKeyframesJSON(w http.ResponseWriter, r *http.Request) {
	var req keyframesRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		respond.ErrorJSON(w, r, http.StatusBadRequest, "invalid JSON body")
		return
	}

	task, err := h.newKeyframesTask(req)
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

// newKeyframesTask mints a job ID and builds the compose_keyframes Task. The ratio and the image
// model are filled in here rather than left to the worker, for the same reason as a comic's: the
// state then always records what the stills were drawn with.
func (h *Handler) newKeyframesTask(req keyframesRequest) (domain.Task, error) {
	jobID, err := domain.NewJobID()
	if err != nil {
		return domain.Task{}, err
	}
	aspectRatio := strings.TrimSpace(req.AspectRatio)
	if aspectRatio == "" {
		aspectRatio = domain.DefaultKeyframeAspectRatio
	}
	cuts := make([]domain.KeyframeCut, len(req.Cuts))
	for i, cut := range req.Cuts {
		cut.ID = strings.TrimSpace(cut.ID)
		cuts[i] = cut
	}
	return domain.Task{
		Command:       domain.TaskCommandComposeKeyframes,
		JobID:         jobID,
		CreatedAt:     time.Now().UTC(),
		Title:         strings.TrimSpace(req.Title),
		Cuts:          cuts,
		CharacterIDs:  trimmedIDs(req.CharacterIDs),
		AspectRatio:   aspectRatio,
		StyleMode:     strings.TrimSpace(req.StyleMode),
		ModelOverride: firstIfEmpty(strings.TrimSpace(req.ImageModel), h.imageModels),
		Seed:          req.Seed,
	}, nil
}

// validateKeyframeCast checks that the cast and every character a cut names are registered, and
// that a cut names nobody outside the cast.
//
// go-comic-kit would demote such a character to a background figure drawn without her
// reference, which for a caller's cut list is a typo turned into the wrong person on screen.
// The error says which cut, so the list can be fixed before any image is paid for.
func (h *Handler) validateKeyframeCast(task domain.Task) error {
	chars := h.roster()
	for _, id := range task.CharacterIDs {
		if chars.GetCharacter(id) == nil {
			return fmt.Errorf("指定されたキャラクターが登録されていません: %s", id)
		}
	}
	for _, cut := range task.Cuts {
		for _, pc := range cut.Characters {
			id := strings.TrimSpace(pc.CharacterID)
			if id == "" {
				continue
			}
			if chars.GetCharacter(id) == nil {
				return fmt.Errorf("カット %s のキャラクターが登録されていません: %s", cut.ID, id)
			}
			if len(task.CharacterIDs) > 0 && !slices.Contains(task.CharacterIDs, id) {
				return fmt.Errorf("カット %s のキャラクターが character_ids にありません: %s", cut.ID, id)
			}
		}
	}
	return nil
}
