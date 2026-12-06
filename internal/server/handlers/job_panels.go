package handlers

import (
	"log/slog"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/shouni/go-serve-kit/respond"

	kitcomic "github.com/shouni/go-comic-kit/comic"
	kitports "github.com/shouni/go-comic-kit/ports"

	"github.com/shouni/ap-story/internal/domain"
)

// The values of panelsResponse.Manuscript.
const (
	manuscriptKept       = "kept"       // line_index is filled where a lyric matches
	manuscriptNone       = "none"       // no manuscript was kept: every line_index is null
	manuscriptUnreadable = "unreadable" // one was expected but could not be read: every line_index is null
)

// panelsResponse is GET /jobs/{jobID}/panels: every panel in script order with what a video
// pipeline needs to place it, and nothing it does not (prompts and the script stay on
// /jobs/{jobID} and /script).
type panelsResponse struct {
	JobID       string `json:"job_id"`
	Title       string `json:"title"`
	Purpose     string `json:"purpose"`
	AspectRatio string `json:"aspect_ratio"`
	// PageComposition is "model" or "layout" (see jobDocument); empty for keyframes.
	PageComposition string `json:"page_composition,omitempty"`
	// Manuscript says whether line_index could be looked up at all: kept / none / unreadable.
	Manuscript string      `json:"manuscript"`
	Panels     []panelInfo `json:"panels"`
}

type panelInfo struct {
	PanelID   string `json:"panel_id"`
	SourceID  string `json:"source_id,omitempty"`
	ChapterID string `json:"chapter_id"`
	// ImageURI is the gs:// URI of the drawn image and ImageURL the app's path that redirects to
	// a signed URL; both are empty while the panel is not drawn.
	ImageURI string `json:"image_uri"`
	ImageURL string `json:"image_url"`
	// AspectRatio is the ratio the image was requested at, or the work's ratio for an image
	// recorded before the kit kept it (and for a panel not drawn yet).
	AspectRatio string `json:"aspect_ratio"`
	ImageSize   string `json:"image_size,omitempty"`
	// SlotAspectRatio is the ratio the panel is drawn at because its page has a recorded
	// layout: the accepted ratio nearest its slot. Empty when the page has none.
	SlotAspectRatio string           `json:"slot_aspect_ratio,omitempty"`
	Shot            string           `json:"shot"`
	Characters      []panelCharacter `json:"characters"`
	Lyrics          []panelLyric     `json:"lyrics"`
}

type panelCharacter struct {
	CharacterID string `json:"character_id"`
	Prominence  string `json:"prominence"`
}

type panelLyric struct {
	Text string `json:"text"`
	// LineIndex is the zero-based line of the manuscript holding the same text (exact after
	// trimming), or null when there is no such line or no manuscript.
	LineIndex *int `json:"line_index"`
}

// JobPanels handles GET /jobs/{jobID}/panels. It is JSON for every caller: the list exists for
// machines (a video pipeline mapping panels to a song's lines), and the detail page already
// shows the same panels to people.
func (h *Handler) JobPanels(w http.ResponseWriter, r *http.Request) {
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

	manuscript, err := h.repository.GetManuscript(r.Context(), jobID)
	status := manuscriptKept
	switch {
	case err != nil:
		// The panels are still worth returning; the caller sees why the indices are missing.
		slog.WarnContext(r.Context(), "could not read the manuscript", "job_id", jobID, "error", err)
		status, manuscript = manuscriptUnreadable, ""
	case manuscript == "":
		status = manuscriptNone
	}

	respond.JSON(w, r, http.StatusOK, h.panelsResponse(jobID, state, manuscript, status))
}

func (h *Handler) panelsResponse(jobID string, state *kitcomic.MangaState, manuscript, status string) panelsResponse {
	purpose := state.Purpose
	if purpose == "" {
		purpose = kitcomic.PurposeComic
	}
	resp := panelsResponse{
		JobID:           jobID,
		Title:           state.Title,
		Purpose:         purpose,
		AspectRatio:     state.AspectRatio,
		PageComposition: pageComposition(state),
		Manuscript:      status,
		Panels:          make([]panelInfo, 0, len(state.Panels)),
	}
	for _, p := range state.Panels {
		info := panelInfo{
			PanelID:     p.ID,
			SourceID:    p.SourceID,
			ChapterID:   p.ChapterID,
			AspectRatio: state.AspectRatio,
			Shot:        p.Shot,
			Characters:  make([]panelCharacter, 0, len(p.Characters)),
			Lyrics:      []panelLyric{},
		}
		if ratio, ok := kitports.SlotAspectRatio(state, p.ID, state.AspectRatio); ok {
			info.SlotAspectRatio = ratio
			if p.Generation == nil {
				info.AspectRatio = ratio
			}
		}
		if g := p.Generation; g != nil && g.ImageURL != "" {
			info.ImageURI = g.ImageURL
			info.ImageURL = h.comicImageWebPath(jobID, g.ImageURL)
			info.ImageSize = g.ImageSize
			if g.AspectRatio != "" {
				info.AspectRatio = g.AspectRatio
			}
		}
		for _, c := range p.Characters {
			info.Characters = append(info.Characters, panelCharacter{CharacterID: c.CharacterID, Prominence: c.Prominence})
		}
		var lyrics []string
		for _, d := range p.Dialogues {
			if d.Kind == kitcomic.DialogueKindLyric {
				lyrics = append(lyrics, d.Text)
			}
		}
		for i, index := range domain.LyricLineIndices(manuscript, lyrics) {
			info.Lyrics = append(info.Lyrics, panelLyric{Text: lyrics[i], LineIndex: index})
		}
		resp.Panels = append(resp.Panels, info)
	}
	return resp
}
