package domain

import (
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	kitcomic "github.com/shouni/go-comic-kit/comic"
)

// MaxKeyframeCuts is the most cuts one compose_keyframes job may carry.
//
// Every cut is one image generation, and the whole job runs inside one Cloud Tasks dispatch
// (PIPELINE_TIMEOUT < TASK_DISPATCH_DEADLINE, at most 30 minutes). At the default
// MAX_CONCURRENCY of 1 an image takes roughly 20-40 seconds, so 30 cuts is 10-20 minutes and
// leaves room for RATE_INTERVAL and a retry of a slow call. It also covers a whole song cut
// every 6-8 seconds. A longer list is split into several jobs rather than raising the cap: a job
// cut off by the deadline is recorded nowhere (see validatePipelineTimeout).
const MaxKeyframeCuts = 30

// maxKeyframeCutIDRunes bounds a cut ID. It is the caller's label, echoed back in the panel
// list, so it only has to be long enough to be meaningful.
const maxKeyframeCutIDRunes = 64

// DefaultKeyframeAspectRatio is the ratio a keyframe job is drawn at when the caller names none.
// Keyframes are start frames for video, which is landscape unless said otherwise.
const DefaultKeyframeAspectRatio = "16:9"

// KeyframeAspectRatios returns the ratios a keyframe job may be drawn at, default first. Unlike
// a comic, a keyframe is a single full-frame still with no page layout, so landscape is fine.
func KeyframeAspectRatios() []string { return []string{"16:9", "9:16", "1:1", "3:4"} }

// KeyframeCut is one cut of a compose_keyframes job: what one still should show.
type KeyframeCut struct {
	// ID is the caller's own ID of the cut (required, unique in the list). It comes back as
	// source_id on the panel the cut becomes.
	ID string `json:"id"`
	// Shot is the framing ("wide", "close-up" …).
	Shot string `json:"shot,omitempty"`
	// Setting is the place and time of day.
	Setting string `json:"setting,omitempty"`
	// VisualAnchor is what the still shows (required).
	VisualAnchor string `json:"visual_anchor"`
	// Characters are who appears. An empty prominence means primary (the cut's subject).
	Characters []kitcomic.PanelCharacter `json:"characters,omitempty"`
}

// validateKeyframeCuts checks the cut list before a job is enqueued: at least one cut, at most
// MaxKeyframeCuts, every cut with an ID and a visual anchor, and no ID twice. go-comic-kit
// checks the same on the worker; checking here answers the caller with a 400 instead of a
// failed job.
func validateKeyframeCuts(cuts []KeyframeCut) error {
	if len(cuts) == 0 {
		return fmt.Errorf("cuts is required for command %q", TaskCommandComposeKeyframes)
	}
	if len(cuts) > MaxKeyframeCuts {
		return fmt.Errorf("cuts has %d entries; one job takes at most %d (split the list into several jobs)", len(cuts), MaxKeyframeCuts)
	}
	seen := make(map[string]struct{}, len(cuts))
	for i, cut := range cuts {
		id := strings.TrimSpace(cut.ID)
		if id == "" {
			return fmt.Errorf("cuts[%d].id is required", i)
		}
		if utf8.RuneCountInString(id) > maxKeyframeCutIDRunes {
			return fmt.Errorf("cuts[%d].id is longer than %d characters", i, maxKeyframeCutIDRunes)
		}
		if _, ok := seen[id]; ok {
			return fmt.Errorf("cuts[%d].id %q appears more than once", i, id)
		}
		seen[id] = struct{}{}
		if strings.TrimSpace(cut.VisualAnchor) == "" {
			return fmt.Errorf("cuts[%d].visual_anchor is required", i)
		}
	}
	return nil
}

// validateKeyframeAspectRatio accepts an empty ratio (the worker draws DefaultKeyframeAspectRatio)
// or one of KeyframeAspectRatios.
func validateKeyframeAspectRatio(ratio string) error {
	if ratio == "" || slices.Contains(KeyframeAspectRatios(), ratio) {
		return nil
	}
	return fmt.Errorf("aspect_ratio must be one of %s", strings.Join(KeyframeAspectRatios(), " / "))
}

// KeyframeCharacterIDs returns every character ID the cuts name, without blanks or duplicates,
// in order of appearance.
func KeyframeCharacterIDs(cuts []KeyframeCut) []string {
	var ids []string
	for _, cut := range cuts {
		for _, pc := range cut.Characters {
			if id := strings.TrimSpace(pc.CharacterID); id != "" && !slices.Contains(ids, id) {
				ids = append(ids, id)
			}
		}
	}
	return ids
}
