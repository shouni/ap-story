package handlers

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

// TestComicOptionsListWhatTheValidatorsAccept submits a script built from every value
// GET /comic-options lists, at the listed limits, and expects it accepted; then each value
// and limit one step past what is listed, and expects a 400. What a caller reads there is
// what a submission is checked against.
func TestComicOptionsListWhatTheValidatorsAccept(t *testing.T) {
	t.Parallel()
	rec := httptest.NewRecorder()
	newTestHandler(t, &fakeTaskQueue{}).ComicOptions(rec, httptest.NewRequest(http.MethodGet, "/comic-options", nil))
	var opts comicOptionsResponse
	if err := json.NewDecoder(rec.Body).Decode(&opts); err != nil {
		t.Fatal(err)
	}
	limits := opts.ScriptLimits
	if len(opts.Shots) == 0 || len(opts.Prominences) == 0 || len(opts.DialogueKinds) == 0 ||
		len(opts.SpeakerlessDialogueKinds) == 0 || len(opts.PageCompositions) != 2 || len(opts.PanelAspectRatios) == 0 ||
		limits.MaxTiers == 0 || limits.MaxPanels == 0 || limits.MaxChapters == 0 {
		t.Fatalf("options lack the script vocabularies or limits: %+v", opts)
	}

	type panel = map[string]any
	newPanel := func(id string) panel { return panel{"id": id, "visual_anchor": "x"} }
	body := func(extra string, pages ...[][]panel) string {
		var ps []any
		for _, tiers := range pages {
			var ts []any
			for _, panels := range tiers {
				ts = append(ts, map[string]any{"panels": panels})
			}
			ps = append(ps, map[string]any{"tiers": ts})
		}
		script, _ := json.Marshal(map[string]any{"chapters": []any{map[string]any{"pages": ps}}})
		return `{"command": "compose_comic_script", "title": "T"` + extra + `, "script": ` + string(script) + `}`
	}
	post := func(b string) int {
		return postKeyframes(t, newTestHandler(t, &fakeTaskQueue{}), b).Code
	}

	// Every listed value, one panel per value, packed into pages at the listed limits.
	var all []panel
	n := 0
	next := func() panel { n++; return newPanel(fmt.Sprintf("p%d", n)) }
	for _, shot := range opts.Shots {
		p := next()
		p["shot"] = shot
		all = append(all, p)
	}
	for _, prominence := range opts.Prominences {
		p := next()
		p["characters"] = []any{map[string]any{"character_id": "metan", "prominence": prominence}}
		all = append(all, p)
	}
	for _, kind := range opts.DialogueKinds {
		p := next()
		line := map[string]any{"kind": kind, "text": strings.Repeat("あ", limits.MaxDialogue)}
		if !slices.Contains(opts.SpeakerlessDialogueKinds, kind) {
			line["speaker_id"] = "metan"
		}
		p["dialogues"] = []any{line}
		all = append(all, p)
	}
	for _, kind := range opts.SpeakerlessDialogueKinds {
		p := next()
		p["dialogues"] = []any{map[string]any{"kind": kind, "text": "x"}}
		all = append(all, p)
	}
	full := next()
	full["dialogues"] = repeatLines(limits.MaxDialogues)
	all = append(all, full)

	var pages [][][]panel
	for len(all) > 0 {
		var tiers [][]panel
		for len(tiers) < limits.MaxTiers && len(all) > 0 {
			take := min(limits.MaxTierPanels, len(all), limits.MaxPagePanels-countPanels(tiers))
			if take <= 0 {
				break
			}
			tiers, all = append(tiers, all[:take]), all[take:]
		}
		pages = append(pages, tiers)
	}
	for _, composition := range opts.PageCompositions {
		if code := post(body(`, "page_composition": "`+composition+`"`, pages...)); code != http.StatusAccepted {
			t.Fatalf("a script of listed values with page_composition %q: status %d, want 202", composition, code)
		}
	}

	// One past each listed value or limit.
	tooWide := make([]panel, limits.MaxTierPanels+1)
	for i := range tooWide {
		tooWide[i] = newPanel(fmt.Sprintf("w%d", i))
	}
	tooTall := make([][]panel, limits.MaxTiers+1)
	for i := range tooTall {
		tooTall[i] = []panel{newPanel(fmt.Sprintf("t%d", i))}
	}
	unlisted := func(key string, value any) [][]panel {
		p := newPanel("u")
		p[key] = value
		return [][]panel{{p}}
	}
	tooMany := make([][][]panel, 0)
	for i := 0; i <= limits.MaxPanels; i++ {
		tooMany = append(tooMany, [][]panel{{newPanel(fmt.Sprintf("m%d", i))}})
	}
	speakerNeeded := ""
	for _, kind := range opts.DialogueKinds {
		if !slices.Contains(opts.SpeakerlessDialogueKinds, kind) {
			speakerNeeded = kind
			break
		}
	}
	for name, b := range map[string]string{
		"a tier too wide":         body("", [][]panel{tooWide}),
		"a page too tall":         body("", tooTall),
		"too many panels":         body("", tooMany...),
		"an unlisted shot":        body("", unlisted("shot", "extreme-close-up")),
		"an unlisted prominence":  body("", unlisted("characters", []any{map[string]any{"character_id": "metan", "prominence": "hero"}})),
		"an unlisted kind":        body("", unlisted("dialogues", []any{map[string]any{"kind": "whisper", "text": "x", "speaker_id": "metan"}})),
		"a missing speaker":       body("", unlisted("dialogues", []any{map[string]any{"kind": speakerNeeded, "text": "x"}})),
		"a line too long":         body("", unlisted("dialogues", []any{map[string]any{"kind": "narration", "text": strings.Repeat("あ", limits.MaxDialogue+1)}})),
		"too many lines":          body("", unlisted("dialogues", repeatLines(limits.MaxDialogues+1))),
		"an unlisted composition": body(`, "page_composition": "collage"`, [][]panel{{newPanel("c")}}),
	} {
		if code := post(b); code != http.StatusBadRequest {
			t.Errorf("%s: status %d, want 400", name, code)
		}
	}
}

func repeatLines(n int) []any {
	lines := make([]any, n)
	for i := range lines {
		lines[i] = map[string]any{"kind": "narration", "text": "x"}
	}
	return lines
}

func countPanels[T any](tiers [][]T) int {
	n := 0
	for _, tier := range tiers {
		n += len(tier)
	}
	return n
}
