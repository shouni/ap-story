package prompts

import (
	"strings"
	"testing"

	"github.com/shouni/go-comic-kit/ports"

	"github.com/shouni/ap-story/internal/domain"
)

func TestDesignPromptBuildsSingleSubject(t *testing.T) {
	t.Parallel()

	system, user, negative, err := testDesignPrompt(t).BuildDesignSheet(&ports.DesignSheetPromptData{
		Descriptions: []string{"Sora (light brown hair)"},
	})
	if err != nil {
		t.Fatalf("BuildDesignSheet failed: %v", err)
	}
	if !strings.Contains(system, "canonical identity reference") {
		t.Errorf("system prompt = %q, want identity-consistency instructions", system)
	}
	if !strings.Contains(system, "one complete, physically connected body") {
		t.Errorf("system prompt = %q, want connected-body instructions", system)
	}
	if !strings.Contains(negative, "Do not include") {
		t.Errorf("negative prompt = %q, want instruction-style exclusion list", negative)
	}
	// imagegen concatenates the negative prompt into the prompt as plain text, so
	// defect vocabulary (extra fingers and so on) actually invites the breakage. This guarantees it is absent.
	for _, defect := range []string{"extra fingers", "fused fingers", "extra limbs", "malformed"} {
		if strings.Contains(negative, defect) {
			t.Errorf("negative prompt contains defect vocabulary %q, which can induce the artifact", defect)
		}
	}
	if !strings.Contains(user, "Sora (light brown hair)") || !strings.Contains(user, "anime style") {
		t.Errorf("user prompt = %q, want description and style suffix", user)
	}
	if !strings.Contains(user, "front view, side view, and back view") {
		t.Errorf("user prompt = %q, want default turnaround layout", user)
	}
	if !strings.Contains(user, "complete connected figure") {
		t.Errorf("user prompt = %q, want connected-figure layout constraint", user)
	}
}

func TestDesignPromptMultiSubject(t *testing.T) {
	t.Parallel()

	_, user, _, err := testDesignPrompt(t).BuildDesignSheet(&ports.DesignSheetPromptData{
		Descriptions: []string{"Sora", "Riku"},
	})
	if err != nil {
		t.Fatalf("BuildDesignSheet failed: %v", err)
	}
	if !strings.Contains(user, "2 DIFFERENT characters") {
		t.Errorf("user prompt = %q, want multi-subject framing", user)
	}
	if !strings.Contains(user, "each character's three views grouped together") {
		t.Errorf("user prompt = %q, want per-character view grouping", user)
	}
	if strings.Contains(user, "of the same character") {
		t.Errorf("user prompt = %q, must not contain single-character layout phrasing", user)
	}
}

func TestDesignPromptSingleViewLayout(t *testing.T) {
	t.Parallel()

	_, user, _, err := testDesignPrompt(t).BuildDesignSheet(&ports.DesignSheetPromptData{
		Descriptions: []string{"Sora"},
		Layout:       ports.DesignLayoutSingleView,
	})
	if err != nil {
		t.Fatalf("BuildDesignSheet failed: %v", err)
	}
	if !strings.Contains(user, "single view, front-facing") {
		t.Errorf("user prompt = %q, want single-view layout", user)
	}
	if strings.Contains(user, "three views") {
		t.Errorf("user prompt = %q, must not contain turnaround layout", user)
	}
}

func TestDesignPromptSingleViewMultiSubject(t *testing.T) {
	t.Parallel()

	_, user, _, err := testDesignPrompt(t).BuildDesignSheet(&ports.DesignSheetPromptData{
		Descriptions: []string{"Sora", "Riku"},
		Layout:       ports.DesignLayoutSingleView,
	})
	if err != nil {
		t.Fatalf("BuildDesignSheet failed: %v", err)
	}
	if !strings.Contains(user, "single view, front-facing") {
		t.Errorf("user prompt = %q, want single-view layout", user)
	}
	if !strings.Contains(user, "side by side") {
		t.Errorf("user prompt = %q, want side-by-side multi-character layout", user)
	}
	if strings.Contains(user, "three views") {
		t.Errorf("user prompt = %q, must not contain turnaround layout", user)
	}
}

func TestDesignPromptRejectsEmptyDescriptions(t *testing.T) {
	t.Parallel()

	if _, _, _, err := testDesignPrompt(t).BuildDesignSheet(&ports.DesignSheetPromptData{}); err == nil {
		t.Error("BuildDesignSheet with no descriptions succeeded, want error")
	}
	if _, _, _, err := testDesignPrompt(t).BuildDesignSheet(nil); err == nil {
		t.Error("BuildDesignSheet(nil) succeeded, want error")
	}
}

// A subject without a reference image (a new character's first sheet) must not be told to
// follow one: with no image the model invents a look, with another subject's it borrows theirs.
func TestDesignPromptDescribesWhichSubjectsHaveAReference(t *testing.T) {
	t.Parallel()

	build := func(descriptions []string, referenced []bool) string {
		t.Helper()
		system, _, _, err := testDesignPrompt(t).BuildDesignSheet(&ports.DesignSheetPromptData{
			Descriptions: descriptions, Referenced: referenced,
		})
		if err != nil {
			t.Fatalf("BuildDesignSheet failed: %v", err)
		}
		return system
	}

	all := build([]string{"Sora"}, []bool{true})
	if !strings.Contains(all, "Treat each attached reference image as the ground truth") {
		t.Errorf("all referenced: system = %q, want the ground-truth rule", all)
	}
	// an older caller passes no flags: every subject had a reference then
	if legacy := build([]string{"Sora"}, nil); legacy != all {
		t.Error("Referenced unset must read as every subject having a reference")
	}

	none := build([]string{"Mio (silver hair)"}, []bool{false})
	if strings.Contains(none, "ground truth") || !strings.Contains(none, "No reference image is attached") {
		t.Errorf("none referenced: system = %q, want the text-only rule and no ground-truth rule", none)
	}

	some := build([]string{"Riku", "Mio"}, []bool{true, false})
	if !strings.Contains(some, "for these subjects only, in this order: Subject 1.") ||
		!strings.Contains(some, "design that character from the text description alone") {
		t.Errorf("some referenced: system = %q, want Subject 1 named and the others drawn from text", some)
	}
}

// The same sheets serve the comics and the music series, so the system prompt names no work.
func TestDesignSystemPromptNamesNoWork(t *testing.T) {
	t.Parallel()

	system, _, _, err := testDesignPrompt(t).BuildDesignSheet(&ports.DesignSheetPromptData{Descriptions: []string{"Mio"}})
	if err != nil {
		t.Fatalf("BuildDesignSheet failed: %v", err)
	}
	for _, word := range []string{"Sora", "Riku", "Nagi", "manga", "mecha"} {
		if strings.Contains(system, word) {
			t.Errorf("system prompt names %q; it serves every work", word)
		}
	}
}

// The supplementary sheets replace the full-body rules, which would forbid what they are made of
// ("floating heads, partial bodies" for portraits, a body for a props sheet).
func TestDesignPromptSupplementaryLayouts(t *testing.T) {
	t.Parallel()

	build := func(layout string) (string, string, string) {
		t.Helper()
		system, user, negative, err := testDesignPrompt(t).BuildDesignSheet(&ports.DesignSheetPromptData{
			Descriptions: []string{"Mio (red armband on the right arm)"}, Referenced: []bool{true}, Layout: layout,
		})
		if err != nil {
			t.Fatalf("BuildDesignSheet(%q) failed: %v", layout, err)
		}
		return system, user, negative
	}

	system, user, negative := build(domain.DesignLayoutExpressions)
	if !strings.Contains(user, "six head-and-shoulders portraits") || strings.Contains(system, "floating heads") ||
		strings.Contains(negative, "extra duplicate figures") {
		t.Errorf("expressions: user = %q / system = %q / negative = %q", user, system, negative)
	}

	system, user, negative = build(domain.DesignLayoutParts)
	if !strings.Contains(user, "with no person in the image") || !strings.Contains(system, "never a person") ||
		strings.Contains(user, "five fingers") || strings.Contains(system, "head to toe") {
		t.Errorf("parts: user = %q / system = %q", user, system)
	}
	if strings.Contains(negative, "close-up detail insets") {
		t.Errorf("parts negative = %q, should not forbid what the sheet is made of", negative)
	}

	system, user, negative = build(domain.DesignLayoutPortrait)
	if !strings.Contains(user, "a single head-and-shoulders portrait") || !strings.Contains(system, "exactly one portrait") ||
		strings.Contains(system, "head to toe") || strings.Contains(system, "six cells") || strings.Contains(user, "five fingers") {
		t.Errorf("portrait: user = %q / system = %q", user, system)
	}
	if strings.Contains(negative, "close-up detail insets") {
		t.Errorf("portrait negative = %q, should not forbid a head-and-shoulders crop", negative)
	}

	system, user, _ = build(domain.DesignLayoutOutfit)
	if !strings.Contains(user, "front view and back view") || !strings.Contains(system, "one complete, physically connected body") {
		t.Errorf("outfit: user = %q / system = %q, want full-body rules", user, system)
	}
}

// The job's own expressions replace the standard six in every part of the prompt, and the count
// and the arrangement follow their number.
func TestDesignPromptCustomExpressions(t *testing.T) {
	t.Parallel()

	faces := []string{"Tired, eyelids lowered.", "holding back tears", "a smile escaping", "relieved", "proud", "sleepy"}
	for n := domain.MinExpressions; n <= domain.MaxExpressions; n++ {
		system, user, negative, err := testDesignPrompt(t).BuildDesignSheet(&ports.DesignSheetPromptData{
			Descriptions: []string{"Sora"},
			Layout:       domain.DesignLayoutExpressions,
			Expressions:  faces[:n],
		})
		if err != nil {
			t.Fatalf("%d expressions: %v", n, err)
		}
		if !strings.Contains(negative, designNegativePromptSupplementary) {
			t.Errorf("%d expressions: negative = %q, want the supplementary list", n, negative)
		}
		count := numberWords[n]
		for _, want := range []string{
			count + " head-and-shoulders portraits arranged " + expressionGrids[n],
			"in all " + count + " portraits",
			"first portrait: Tired, eyelids lowered; second portrait: holding back tears",
			ordinalWords[n-1] + " portrait: " + strings.TrimRight(faces[n-1], "."),
		} {
			if !strings.Contains(user, want) {
				t.Errorf("%d expressions: user prompt = %q, want %q", n, user, want)
			}
		}
		if expressionGrids[n] == "" {
			t.Errorf("no arrangement for %d portraits", n)
		}
		if strings.Contains(user, "quiet sadness") {
			t.Errorf("%d expressions: the standard moods are still in the prompt", n)
		}
		if !strings.Contains(system, "Keep the "+count+" cells") || strings.Contains(system, "%!") || strings.Contains(user, "%!") {
			t.Errorf("%d expressions: system prompt = %q", n, system)
		}
	}

	if _, _, _, err := testDesignPrompt(t).BuildDesignSheet(&ports.DesignSheetPromptData{
		Descriptions: []string{"Sora"}, Layout: domain.DesignLayoutExpressions, Expressions: append(faces, "one more"),
	}); err == nil {
		t.Error("more expressions than a sheet holds succeeded, want error")
	}
}
