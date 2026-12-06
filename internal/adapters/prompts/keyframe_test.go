package prompts

import (
	"strings"
	"testing"

	"github.com/shouni/go-comic-kit/comic"
	"github.com/shouni/go-comic-kit/ports"
)

func keyframeData(t *testing.T, purpose, style string) *ports.PanelPromptData {
	t.Helper()
	return &ports.PanelPromptData{
		Panel: comic.Panel{
			ID: "ch01-p01", Shot: "wide", Setting: "highway at night", VisualAnchor: "city lights streak past",
			Characters: []comic.PanelCharacter{{CharacterID: "zundamon", Prominence: comic.ProminencePrimary}},
		},
		Characters:  testCharacters(t),
		SubjectIDs:  []string{"zundamon"},
		StyleMode:   style,
		AspectRatio: "16:9",
		Purpose:     purpose,
	}
}

// A keyframe is a full-frame still for a video clip: no panel framing, no lettering of any kind,
// and the same identity rules as a panel.
func TestKeyframePromptAsksForAFullBleedStillWithoutText(t *testing.T) {
	t.Parallel()

	system, user, negative, err := testPanelPrompt(t).BuildPanel(keyframeData(t, comic.PurposeKeyframes, ""))
	if err != nil {
		t.Fatalf("BuildPanel: %v", err)
	}
	for _, want := range []string{"Cinematic keyframe still, full-bleed 16:9 frame.", "[Subject 1: ずんだもん", "No panel border, no text, no signage, no letters."} {
		if !strings.Contains(user, want) {
			t.Errorf("user prompt lacks %q\n%s", want, user)
		}
	}
	if strings.Contains(user, "Manga panel") {
		t.Error("a keyframe is still worded as a manga panel")
	}
	for _, want := range []string{"cinematic keyframe", "no panel border", "signage", "correspond to [Subject N]", "five fingers"} {
		if !strings.Contains(system, want) {
			t.Errorf("system prompt lacks %q", want)
		}
	}
	for _, want := range []string{"speech bubble", "panel border", "screentone", "signage"} {
		if !strings.Contains(negative, want) {
			t.Errorf("negative prompt lacks %q", want)
		}
	}
}

// A comic panel is unchanged by the keyframe branch.
func TestComicPanelPromptIsUntouchedByTheKeyframeBranch(t *testing.T) {
	t.Parallel()

	for _, purpose := range []string{"", comic.PurposeComic} {
		system, user, negative, err := testPanelPrompt(t).BuildPanel(keyframeData(t, purpose, ""))
		if err != nil {
			t.Fatalf("BuildPanel: %v", err)
		}
		if system != panelSystemPrompt || !strings.HasPrefix(user, "Manga panel illustration.") || !strings.HasSuffix(user, "No speech bubbles, no text.") {
			t.Errorf("purpose %q: the comic panel prompt changed\n%s", purpose, user)
		}
		if strings.Contains(negative, "panel border") {
			t.Errorf("purpose %q: the comic negative prompt gained keyframe words", purpose)
		}
	}
}

// A style that asks for screentone (manga_mono) must not get it negated by the keyframe words.
func TestKeyframeNegativeKeepsWhatTheStyleAsksFor(t *testing.T) {
	t.Parallel()

	_, _, negative, err := testPanelPrompt(t).BuildPanel(keyframeData(t, comic.PurposeKeyframes, "manga_mono"))
	if err != nil {
		t.Fatalf("BuildPanel: %v", err)
	}
	if strings.Contains(negative, "screentone") {
		t.Errorf("the negative prompt excludes screentone, which manga_mono asks for: %s", negative)
	}
	if !strings.Contains(negative, "panel border") {
		t.Error("the framing exclusions were dropped too")
	}
}
