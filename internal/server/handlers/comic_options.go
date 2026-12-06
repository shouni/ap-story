package handlers

import (
	"net/http"

	"github.com/shouni/ap-story/internal/adapters/prompts"
	"github.com/shouni/ap-story/internal/domain"

	"github.com/shouni/go-serve-kit/respond"
)

// comicOptionsResponse is the response of GET /comic-options.
//
// It returns as JSON the same lists shown in the form's <select>. A browser can choose
// by looking at the options, but a JSON API caller (an agent through the MCP server) has
// no way to know what can be specified. The allowlist at enqueue is this list, so
// sending blind gives a 400.
type comicOptionsResponse struct {
	// ScriptModes / StyleModes come with descriptions. A mode name alone is not enough to choose.
	ScriptModes []comicModeOption `json:"script_modes"`
	StyleModes  []comicModeOption `json:"style_modes"`
	// The head of TextModels / ImageModels is the default model.
	TextModels  []string `json:"text_models"`
	ImageModels []string `json:"image_models"`
	// Langs / AspectRatios are the values compose_comic accepts for lang and aspect_ratio.
	// The head of each is what an omitted value means (for the ratio, unless the deployment
	// sets IMAGE_ASPECT_RATIO).
	Langs        []string `json:"langs"`
	AspectRatios []string `json:"aspect_ratios"`
	// KeyframeAspectRatios are the values compose_keyframes accepts for aspect_ratio (the head is
	// what an omitted value means), and MaxKeyframeCuts the most cuts one job takes.
	KeyframeAspectRatios []string `json:"keyframe_aspect_ratios"`
	MaxKeyframeCuts      int      `json:"max_keyframe_cuts"`

	// The vocabularies a compose_comic_script body (and a script edit) is checked against.
	// Shots is what a panel's shot may be (or empty), Prominences a character's prominence
	// (empty means primary), DialogueKinds a line's kind (empty reads as speech), and
	// SpeakerlessDialogueKinds the kinds a line may have without a speaker_id.
	Shots                    []string `json:"shots"`
	Prominences              []string `json:"prominences"`
	DialogueKinds            []string `json:"dialogue_kinds"`
	SpeakerlessDialogueKinds []string `json:"speakerless_dialogue_kinds"`
	// PageCompositions are the values of page_composition: "model" (the image model composes
	// and letters each page) or "layout" (laid out and lettered in code, no AI call).
	PageCompositions []string `json:"page_compositions"`
	// PanelAspectRatios are the ratios a panel may be drawn at; a panel on a page with a
	// recorded layout is drawn at the one nearest its slot (slot_aspect_ratio on /panels).
	PanelAspectRatios []string `json:"panel_aspect_ratios"`
	// ScriptLimits bound a compose_comic_script body: its page layouts and its size.
	ScriptLimits domain.LayoutLimits `json:"script_limits"`
}

// comicModeOption describes one script mode or style mode.
// Its source is the template's front matter / styles.json as is.
type comicModeOption struct {
	Name      string `json:"name"`
	Direction string `json:"direction,omitempty"`
	UseWhen   string `json:"use_when,omitempty"`
	Avoids    string `json:"avoids,omitempty"`
	Category  string `json:"category,omitempty"`
	// Cast / MaxChapters / MaxPanels / MaxPanelsPerPage are a script mode's format: who its works may use and how
	// long they run. Absent means no limit of its own. A caller reads them to know that a mode
	// makes a one-page work before submitting to it.
	Cast        []string `json:"cast,omitempty"`
	MaxChapters int      `json:"max_chapters,omitempty"`
	MaxPanels   int      `json:"max_panels,omitempty"`
	// MaxPanelsPerPage is the mode's page limit when it has its own.
	MaxPanelsPerPage int `json:"max_panels_per_page,omitempty"`
}

// ComicOptions handles GET /comic-options and returns the modes and models
// a generation job can specify.
func (h *Handler) ComicOptions(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		respond.ErrorJSON(w, r, http.StatusMethodNotAllowed, "method not allowed")
		return
	}

	respond.JSON(w, r, http.StatusOK, comicOptionsResponse{
		ScriptModes:          comicModeOptions(h.scriptModes),
		StyleModes:           comicModeOptions(h.styleModes),
		TextModels:           h.geminiModels,
		ImageModels:          h.imageModels,
		Langs:                domain.SupportedLangs(),
		AspectRatios:         domain.ComicAspectRatios(),
		KeyframeAspectRatios: domain.KeyframeAspectRatios(),
		MaxKeyframeCuts:      domain.MaxKeyframeCuts,

		Shots:                    domain.ScriptShots(),
		Prominences:              domain.Prominences(),
		DialogueKinds:            domain.DialogueKinds(),
		SpeakerlessDialogueKinds: domain.SpeakerlessDialogueKinds(),
		PageCompositions:         domain.PageCompositions(),
		PanelAspectRatios:        domain.PanelAspectRatios(),
		ScriptLimits:             domain.ScriptLayoutLimits(),
	})
}

func comicModeOptions(modes []prompts.ModeInfo) []comicModeOption {
	options := make([]comicModeOption, 0, len(modes))
	for _, mode := range modes {
		options = append(options, comicModeOption{
			Name:        mode.Name,
			Direction:   mode.Direction,
			UseWhen:     mode.UseWhen,
			Avoids:      mode.Avoids,
			Category:    mode.Category,
			Cast:        mode.Cast,
			MaxChapters: mode.MaxChapters,
			MaxPanels:   mode.MaxPanels,

			MaxPanelsPerPage: mode.MaxPanelsPerPage,
		})
	}
	return options
}
