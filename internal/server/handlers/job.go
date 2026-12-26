package handlers

import (
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strings"

	"github.com/go-chi/chi/v5"
	kitcomic "github.com/shouni/go-comic-kit/comic"
	kitports "github.com/shouni/go-comic-kit/ports"
	"github.com/shouni/go-serve-kit/respond"

	"github.com/shouni/ap-story/internal/domain"
)

// This file gathers the paths where people and machines look at the same thing.
//
// Keeping two implementations that differ only in representation makes the screen and the machine-readable
// result disagree when only one is fixed. Fetching and validation happen once, and Accept decides HTML or JSON
// at the end. Things only one kind of reader has (input forms, regeneration instructions, image
// transfers and so on) are separate resources and do not live here.

// historyListData is the data passed to the history.html template: one page of one kind.
type historyListData struct {
	domain.ComicHistoryPage
	// Kind is the listed kind, which the tabs and the pager links keep.
	Kind domain.JobKind
	// Keyframes says the listed kind is keyframes (its rows have no chapters or pages).
	Keyframes bool
}

// JobList returns the list of works (GET /jobs?page=), or of keyframe sets with ?kind=keyframes.
//
// The two are separate listings, not one mixed list, because a row means something different:
// a work is read as pages, a keyframe set is a list of stills handed to a video pipeline. An
// unknown kind is a 400, not the works: a typo should not look like an empty listing.
func (h *Handler) JobList(w http.ResponseWriter, r *http.Request) {
	kind, err := parseListKind(r)
	if err != nil {
		respond.Error(w, r, http.StatusBadRequest, err.Error())
		return
	}
	page := parseHistoryPage(r)
	historyPage, err := h.repository.ListHistoryPage(r.Context(), kind, page, defaultHistoryPageSize)
	if err != nil {
		respond.ServerError(w, r, http.StatusInternalServerError, err, "failed to list comic history", "kind", kind)
		return
	}

	if respond.WantsJSON(w, r) {
		respond.JSON(w, r, http.StatusOK, historyPage)
		return
	}
	title := "作品履歴"
	if kind == domain.JobKindKeyframes {
		title = "キーフレーム"
	}
	h.render(w, r, http.StatusOK, "history.html", title, historyListData{
		ComicHistoryPage: historyPage,
		Kind:             kind,
		Keyframes:        kind == domain.JobKindKeyframes,
	})
}

// parseListKind reads ?kind=. Empty means the works (comic).
func parseListKind(r *http.Request) (domain.JobKind, error) {
	raw := domain.JobKind(strings.TrimSpace(r.URL.Query().Get("kind")))
	if raw == "" {
		return domain.JobKindComic, nil
	}
	if slices.Contains(domain.ListableJobKinds(), raw) {
		return raw, nil
	}
	return "", fmt.Errorf("kind は %s / %s のいずれかです", domain.JobKindComic, domain.JobKindKeyframes)
}

// jobDocument is the JSON response of GET /jobs/{jobID}.
//
// On top of the progress (JobStatus), for a job whose state can be read the work's state goes in the same document.
// The same URL reads in the same shape from just after enqueue until delete, so the caller never
// switches URLs. The state is nested because it also has job_id and title of its own, and laid flat
// encoding/json would drop both keys.
type jobDocument struct {
	domain.JobStatus
	Comic any `json:"comic,omitempty"`
	// PageComposition is how the work's pages are composed: "model" (the image model, also
	// what a work that records nothing means) or "layout" (laid out and lettered in code).
	PageComposition string `json:"page_composition,omitempty"`
	// SlotAspectRatios maps a panel ID to the ratio it is drawn at because its page has a
	// recorded layout (the nearest accepted ratio to its slot). A panel not listed is drawn at
	// the work's ratio.
	SlotAspectRatios map[string]string `json:"slot_aspect_ratios,omitempty"`
}

// pageComposition returns the work's effective page composition.
func pageComposition(state *kitcomic.MangaState) string {
	if state.IsKeyframes() {
		return ""
	}
	if state.PageComposition == "" {
		return kitcomic.PageCompositionModel
	}
	return state.PageComposition
}

// slotAspectRatios returns the ratio of every panel drawn at its slot's shape (kitports.SlotAspectRatio).
func slotAspectRatios(state *kitcomic.MangaState) map[string]string {
	var out map[string]string
	for _, p := range state.Panels {
		if ratio, ok := kitports.SlotAspectRatio(state, p.ID, state.AspectRatio); ok {
			if out == nil {
				out = make(map[string]string)
			}
			out[p.ID] = ratio
		}
	}
	return out
}

// Job returns one job (GET /jobs/{jobID}).
//
// If the state (comic_state.json) can be read, it is the work's details; if not yet, the progress. The screen
// shows the "in progress or missing" notice, and a machine gets the status if recorded, or 404 if not.
// A design-sheet job has no state, so it is always the progress (its artifacts are listed
// under /characters/{characterID}).
func (h *Handler) Job(w http.ResponseWriter, r *http.Request) {
	jobID := chi.URLParam(r, "jobID")
	if err := domain.ValidateJobID(jobID); err != nil {
		respond.Error(w, r, http.StatusBadRequest, "invalid job id")
		return
	}

	status := h.loadJobStatus(r, jobID)
	state, err := h.repository.GetState(r.Context(), jobID)

	if respond.WantsJSON(w, r) {
		switch {
		case err == nil:
			respond.JSON(w, r, http.StatusOK, jobDocument{
				JobStatus:        completedStatus(jobID, status),
				Comic:            state,
				PageComposition:  pageComposition(state),
				SlotAspectRatios: slotAspectRatios(state),
			})
		case status != nil && errors.Is(err, domain.ErrStateNotFound):
			respond.JSON(w, r, http.StatusOK, *status)
		default:
			writeStateError(w, r, jobID, err)
		}
		return
	}

	if err != nil {
		if !errors.Is(err, domain.ErrStateNotFound) {
			slog.ErrorContext(r.Context(), "failed to load comic state", "job_id", jobID, "error", err)
			http.Error(w, "作品の読み込みに失敗しました。時間をおいて開き直してください。", http.StatusBadGateway)
			return
		}
		code := http.StatusNotFound
		if status != nil {
			// If there is a record, it is "not yet" rather than "missing", so the notice is a success response.
			code = http.StatusOK
		}
		h.render(w, r, code, "history_pending.html", "処理中または未存在", historyPendingData{JobID: jobID})
		return
	}
	if state.IsKeyframes() {
		h.render(w, r, http.StatusOK, "keyframes_detail.html", state.Title, h.buildKeyframesDetailData(jobID, state))
		return
	}
	h.render(w, r, http.StatusOK, "history_detail.html", state.Title, h.buildDetailData(jobID, state))
}

// loadJobStatus returns the recorded progress. It is nil when there is none (a job older than the status
// feature) or it cannot be read. Unreadable is not an error because the work's details can be drawn from the state.
func (h *Handler) loadJobStatus(r *http.Request, jobID string) *domain.JobStatus {
	if h.jobStatus == nil {
		return nil
	}
	status, err := h.jobStatus.Get(r.Context(), jobID)
	if err != nil {
		if !errors.Is(err, domain.ErrJobStatusNotFound) {
			slog.WarnContext(r.Context(), "failed to load job status", "job_id", jobID, "error", err)
		}
		return nil
	}
	return &status
}

// completedStatus returns the status of a job whose state could be read. Even a job with no record
// has at least its script done once its state can be read.
func completedStatus(jobID string, status *domain.JobStatus) domain.JobStatus {
	if status != nil {
		return *status
	}
	var completed domain.JobStatus
	completed.JobID = jobID
	completed.State = domain.JobStateSucceeded
	return completed
}

// Characters returns every character in characters.json.
//
// The screen rewrites thumbnail URLs to web paths, but machines get the reference URLs exactly
// as defined. A rewritten URL is tied to the screen's image endpoint, so for a machine
// it would not say where the material lives.
func (h *Handler) Characters(w http.ResponseWriter, r *http.Request) {
	chars := h.roster()
	if respond.WantsJSON(w, r) {
		items := make([]characterSummaryResponse, 0, chars.Len())
		for _, c := range chars.All() {
			items = append(items, characterSummaryResponse{
				ID:           c.ID,
				Name:         c.Name,
				ReferenceURL: c.ReferenceURL,
			})
		}
		respond.JSON(w, r, http.StatusOK, items)
		return
	}

	items := make([]characterListItem, 0, chars.Len())
	for _, c := range chars.All() {
		items = append(items, characterListItem{
			ID:                c.ID,
			Name:              c.Name,
			ThumbnailImageURL: h.characterReferenceWebPath(c.ReferenceURL),
		})
	}
	h.render(w, r, http.StatusOK, "characters.html", "Characters", items)
}

// Character returns the master reference images and the design-sheet history.
//
// The screen cuts the history at characterDetailHistoryLimit items, but machines get everything.
// The screen's limit is for a readable list, not a reason to drop the one image the caller
// is looking for.
func (h *Handler) Character(w http.ResponseWriter, r *http.Request) {
	characterID := chi.URLParam(r, "characterID")
	char := h.roster().GetCharacter(characterID)
	if char == nil {
		respond.Error(w, r, http.StatusNotFound, "character not found")
		return
	}

	if respond.WantsJSON(w, r) {
		history, err := h.repository.ListCharacterDesignHistory(r.Context(), characterID)
		if err != nil {
			respond.ServerError(w, r, http.StatusInternalServerError, err, "failed to list character design history", "character_id", characterID)
			return
		}
		respond.JSON(w, r, http.StatusOK, characterDetailResponse{
			ID:            char.ID,
			Name:          char.Name,
			ReferenceURL:  char.ReferenceURL,
			ReferenceURLs: char.ReferenceURLs,
			Sheets:        char.Sheets,
			Looks:         newCharacterLookResponses(char),
			History:       history,
		})
		return
	}

	data := characterDetailData{
		CharacterID: characterID,
		Name:        char.Name,
		References:  h.buildCharacterReferences(char.ReferenceURL, char.ReferenceURLs),
		Looks:       h.buildCharacterLooks(char),
		Sheets:      h.buildCharacterSheets(char),
	}

	history, err := h.buildCharacterHistoryImages(r, characterID)
	if err != nil {
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	data.HistoryTotal = len(history)
	if len(history) > characterDetailHistoryLimit {
		history = history[:characterDetailHistoryLimit]
	}
	data.History = history

	h.render(w, r, http.StatusOK, "character_detail.html", char.Name, data)
}
