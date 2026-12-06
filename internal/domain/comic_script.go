package domain

import (
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	kitcomic "github.com/shouni/go-comic-kit/comic"
)

// MaxScriptPanels is the most panels one compose_comic_script job may carry.
//
// Every panel is one image generation, and the import, the panels and the pages run inside one
// Cloud Tasks dispatch (PIPELINE_TIMEOUT < TASK_DISPATCH_DEADLINE, at most 30 minutes). At the
// default MAX_CONCURRENCY of 1 a panel takes roughly 20-40 seconds, so 48 panels is 16-32
// minutes: a script near the cap may run out of time, and render_comic then draws what is
// missing (the import and every drawn panel are saved). Pages laid out in code cost no AI call.
// The cap stays at the size of a generated work (compose_comic's chapters times panels) so a
// script is not cut off at submission for being a normal length.
const MaxScriptPanels = 48

// maxScriptPanelIDRunes bounds a caller's panel ID, as for a keyframe cut.
const maxScriptPanelIDRunes = 64

// maxScriptChapters bounds the chapters of one script.
const maxScriptChapters = 12

// ComicScript is a whole comic script written by the caller (compose_comic_script):
// chapters, pages, tiers and panels, with the layout of every page. It is imported as written
// (go-comic-kit's ImportScript); nothing is generated but the images.
type ComicScript struct {
	Chapters []ComicScriptChapter `json:"chapters"`
}

// ComicScriptChapter is one chapter of a ComicScript.
type ComicScriptChapter struct {
	Title   string            `json:"title,omitempty"`
	Summary string            `json:"summary,omitempty"`
	Pages   []ComicScriptPage `json:"pages"`
}

// ComicScriptPage is one page: its tiers from top to bottom.
type ComicScriptPage struct {
	Tiers []ComicScriptTier `json:"tiers"`
}

// ComicScriptTier is one row of panels, in reading order (right to left on a Japanese page).
type ComicScriptTier struct {
	// Height is the tier's height relative to the page's other tiers (0 means 1).
	Height float64            `json:"height,omitempty"`
	Panels []ComicScriptPanel `json:"panels"`
}

// ComicScriptPanel is one panel of a ComicScript.
type ComicScriptPanel struct {
	// ID is the caller's own ID (required, unique in the script). It comes back as source_id.
	ID string `json:"id"`
	// Width is the panel's width relative to the other panels of its tier (0 means 1).
	Width float64 `json:"width,omitempty"`
	// Shot is one of ScriptShots, or empty.
	Shot    string `json:"shot,omitempty"`
	Setting string `json:"setting,omitempty"`
	// VisualAnchor is what the panel shows (required).
	VisualAnchor string                    `json:"visual_anchor"`
	Characters   []kitcomic.PanelCharacter `json:"characters,omitempty"`
	Dialogues    []ScriptDialogue          `json:"dialogues,omitempty"`
}

// PanelCount returns the number of panels in the script.
func (s *ComicScript) PanelCount() int {
	if s == nil {
		return 0
	}
	n := 0
	for _, ch := range s.Chapters {
		for _, page := range ch.Pages {
			for _, tier := range page.Tiers {
				n += len(tier.Panels)
			}
		}
	}
	return n
}

// eachPanel calls fn for every panel of the script with a label naming its place (for errors).
func (s *ComicScript) eachPanel(fn func(where string, panel ComicScriptPanel) error) error {
	for c, ch := range s.Chapters {
		for p, page := range ch.Pages {
			for t, tier := range page.Tiers {
				for i, panel := range tier.Panels {
					where := fmt.Sprintf("chapters[%d].pages[%d].tiers[%d].panels[%d]", c, p, t, i)
					if id := strings.TrimSpace(panel.ID); id != "" {
						where += " (" + id + ")"
					}
					if err := fn(where, panel); err != nil {
						return err
					}
				}
			}
		}
	}
	return nil
}

// CharacterIDs returns every character the script names (in panels and as speakers), without
// blanks or duplicates, in order of appearance.
func (s *ComicScript) CharacterIDs() []string {
	var ids []string
	add := func(id string) {
		if id = strings.TrimSpace(id); id != "" && !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}
	_ = s.eachPanel(func(_ string, panel ComicScriptPanel) error {
		for _, pc := range panel.Characters {
			add(pc.CharacterID)
		}
		for _, line := range panel.Dialogues {
			add(line.SpeakerID)
		}
		return nil
	})
	return ids
}

// validateComicScript checks a script before a job is enqueued: its structure against the
// layout limits (ScriptLayoutLimits), unique panel IDs, a visual anchor per panel, the shot,
// prominence and dialogue vocabularies, and the dialogue limits. go-comic-kit checks the
// structure again on the worker; checking here answers with a 400 naming the place instead of
// a failed job.
func validateComicScript(s *ComicScript) error {
	if s == nil || len(s.Chapters) == 0 {
		return fmt.Errorf("script.chapters is required for command %q", TaskCommandComposeComicScript)
	}
	if len(s.Chapters) > maxScriptChapters {
		return fmt.Errorf("script has %d chapters; one job takes at most %d", len(s.Chapters), maxScriptChapters)
	}
	if n := s.PanelCount(); n > MaxScriptPanels {
		return fmt.Errorf("script has %d panels; one job takes at most %d (split the work into several jobs)", n, MaxScriptPanels)
	}
	limits := ScriptLayoutLimits()
	for c, ch := range s.Chapters {
		if len(ch.Pages) == 0 {
			return fmt.Errorf("chapters[%d].pages is required", c)
		}
		for p, page := range ch.Pages {
			where := fmt.Sprintf("chapters[%d].pages[%d]", c, p)
			if err := validateScriptPage(where, page, limits); err != nil {
				return err
			}
		}
	}

	seen := map[string]bool{}
	return s.eachPanel(func(where string, panel ComicScriptPanel) error {
		id := strings.TrimSpace(panel.ID)
		switch {
		case id == "":
			return fmt.Errorf("%s.id is required", where)
		case utf8.RuneCountInString(id) > maxScriptPanelIDRunes:
			return fmt.Errorf("%s.id is longer than %d characters", where, maxScriptPanelIDRunes)
		case seen[id]:
			return fmt.Errorf("%s.id %q appears more than once", where, id)
		}
		seen[id] = true
		if strings.TrimSpace(panel.VisualAnchor) == "" {
			return fmt.Errorf("%s.visual_anchor is required", where)
		}
		if shot := strings.TrimSpace(panel.Shot); shot != "" && !slices.Contains(ScriptShots(), shot) {
			return fmt.Errorf("%s.shot must be one of %s", where, strings.Join(ScriptShots(), " / "))
		}
		for i, pc := range panel.Characters {
			if strings.TrimSpace(pc.CharacterID) == "" {
				return fmt.Errorf("%s.characters[%d].character_id is required", where, i)
			}
			if pc.Prominence != "" && !slices.Contains(Prominences(), pc.Prominence) {
				return fmt.Errorf("%s.characters[%d].prominence must be one of %s", where, i, strings.Join(Prominences(), " / "))
			}
		}
		return validateScriptDialogues(where, panel.Dialogues)
	})
}

// validateScriptPage checks one page's tiers and weights against the layout limits.
func validateScriptPage(where string, page ComicScriptPage, limits LayoutLimits) error {
	if len(page.Tiers) == 0 || len(page.Tiers) > limits.MaxTiers {
		return fmt.Errorf("%s has %d tiers; a page has 1 to %d", where, len(page.Tiers), limits.MaxTiers)
	}
	panels := 0
	heights := make([]float64, len(page.Tiers))
	for t, tier := range page.Tiers {
		if len(tier.Panels) == 0 || len(tier.Panels) > limits.MaxTierPanels {
			return fmt.Errorf("%s.tiers[%d] has %d panels; a tier has 1 to %d", where, t, len(tier.Panels), limits.MaxTierPanels)
		}
		panels += len(tier.Panels)
		heights[t] = tier.Height
		widths := make([]float64, len(tier.Panels))
		for i, panel := range tier.Panels {
			widths[i] = panel.Width
		}
		if err := validateLayoutWeights(fmt.Sprintf("%s.tiers[%d] widths", where, t), widths, limits); err != nil {
			return err
		}
	}
	if panels > limits.MaxPagePanels {
		return fmt.Errorf("%s has %d panels; a page has at most %d", where, panels, limits.MaxPagePanels)
	}
	return validateLayoutWeights(where+" tier heights", heights, limits)
}

// validateLayoutWeights checks relative weights: each 0 (even) or within the weight range, and
// the largest at most MaxWeightRatio times the smallest (0 counting as 1).
func validateLayoutWeights(where string, weights []float64, limits LayoutLimits) error {
	lo, hi := 0.0, 0.0
	for i, w := range weights {
		if w != 0 && (w < limits.MinWeight || w > limits.MaxWeight) {
			return fmt.Errorf("%s: %g is outside %g-%g (0 means even)", where, w, limits.MinWeight, limits.MaxWeight)
		}
		if w == 0 {
			w = 1
		}
		if i == 0 || w < lo {
			lo = w
		}
		if w > hi {
			hi = w
		}
	}
	if lo > 0 && hi/lo > limits.MaxWeightRatio {
		return fmt.Errorf("%s: the largest is more than %g times the smallest", where, limits.MaxWeightRatio)
	}
	return nil
}

// validateScriptDialogues checks a provided panel's lines with the rules of a script edit
// (ScriptPanel.normalizedDialogues): the count, the length, the kind, and a speaker where the
// kind needs one. Whether a speaker is registered is checked by the handler, which has the roster.
func validateScriptDialogues(where string, lines []ScriptDialogue) error {
	if len(lines) > MaxDialoguesPerPanel {
		return fmt.Errorf("%s has %d dialogue lines; a panel has at most %d", where, len(lines), MaxDialoguesPerPanel)
	}
	for i, line := range lines {
		text := strings.TrimSpace(line.Text)
		if text == "" {
			return fmt.Errorf("%s.dialogues[%d].text is required", where, i)
		}
		if n := utf8.RuneCountInString(text); n > MaxDialogueRunes {
			return fmt.Errorf("%s.dialogues[%d].text has %d characters; at most %d", where, i, n, MaxDialogueRunes)
		}
		kind := strings.TrimSpace(line.Kind)
		if !isKnownDialogueKind(kind) {
			return fmt.Errorf("%s.dialogues[%d].kind must be one of %s", where, i, strings.Join(DialogueKinds(), " / "))
		}
		if strings.TrimSpace(line.SpeakerID) == "" && !speakerOptional(kind) {
			return fmt.Errorf("%s.dialogues[%d] needs a speaker_id (only %s lines may have none)",
				where, i, strings.Join(SpeakerlessDialogueKinds(), " / "))
		}
	}
	return nil
}

// validatePageComposition accepts an empty value (the command's default) or one of
// PageCompositions.
func validatePageComposition(mode string) error {
	if mode == "" || slices.Contains(PageCompositions(), mode) {
		return nil
	}
	return fmt.Errorf("page_composition must be one of %s", strings.Join(PageCompositions(), " / "))
}
