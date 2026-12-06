package domain

import (
	kitcomic "github.com/shouni/go-comic-kit/comic"
	kitports "github.com/shouni/go-comic-kit/ports"
)

// The closed vocabularies a caller writes into a script. Each is one list here, read by the
// validators and by GET /comic-options, so what the options say and what a submission is
// checked against cannot drift (TestComicOptionsListWhatTheValidatorsAccept). Where
// go-comic-kit owns the vocabulary the list delegates to it.

// ScriptShots returns the shot values a provided script may use. They are the generated
// script's own (assets/prompts/chapter), and the page prompt's layout weighs them
// (prompts.isWideShot / isCloseShot).
func ScriptShots() []string { return []string{"close-up", "medium", "wide", "bird's-eye"} }

// Prominences returns a panel character's accepted prominence values (empty means primary).
func Prominences() []string { return kitcomic.Prominences() }

// DialogueKinds returns the accepted dialogue kinds (empty reads as speech).
func DialogueKinds() []string { return kitcomic.DialogueKinds() }

// SpeakerlessDialogueKinds returns the kinds a line may have without a speaker: a caption, a
// sound effect and a sung line.
func SpeakerlessDialogueKinds() []string {
	return []string{kitcomic.DialogueKindNarration, kitcomic.DialogueKindSFX, kitcomic.DialogueKindLyric}
}

// PageCompositions returns how a work's pages may be composed: by the image model ("model")
// or laid out and lettered in code ("layout").
func PageCompositions() []string { return kitcomic.PageCompositions() }

// PanelAspectRatios returns every ratio a panel may be drawn at. A panel on a page with a
// recorded layout is drawn at the one nearest its slot.
func PanelAspectRatios() []string { return kitports.AspectRatios() }

// LayoutLimits are the bounds of a provided script's page layouts.
type LayoutLimits struct {
	MaxTiers       int     `json:"max_tiers"`
	MaxTierPanels  int     `json:"max_tier_panels"`
	MaxPagePanels  int     `json:"max_page_panels"`
	MinWeight      float64 `json:"min_weight"`
	MaxWeight      float64 `json:"max_weight"`
	MaxWeightRatio float64 `json:"max_weight_ratio"`
	MaxChapters    int     `json:"max_chapters"`
	MaxPanels      int     `json:"max_panels"`
	MaxDialogues   int     `json:"max_dialogues_per_panel"`
	MaxDialogue    int     `json:"max_dialogue_runes"`
}

// ScriptLayoutLimits returns the limits a provided script is checked against: go-comic-kit's
// layout limits plus this service's per-job and per-panel caps.
func ScriptLayoutLimits() LayoutLimits {
	return LayoutLimits{
		MaxTiers:       kitcomic.MaxLayoutTiers,
		MaxTierPanels:  kitcomic.MaxLayoutTierPanels,
		MaxPagePanels:  kitcomic.MaxLayoutPanels,
		MinWeight:      kitcomic.MinLayoutWeight,
		MaxWeight:      kitcomic.MaxLayoutWeight,
		MaxWeightRatio: kitcomic.MaxLayoutWeightRatio,
		MaxChapters:    MaxScriptChapters,
		MaxPanels:      MaxScriptPanels,
		MaxDialogues:   MaxDialoguesPerPanel,
		MaxDialogue:    MaxDialogueRunes,
	}
}
