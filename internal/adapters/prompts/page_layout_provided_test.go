package prompts

import (
	"strings"
	"testing"

	"github.com/shouni/go-comic-kit/comic"
	"github.com/shouni/go-comic-kit/ports"
)

// A layout the kit hands over (a provided script's) places the panels as written: a 6:4 tier,
// a three-panel tier with a center panel, heights from the tier weights.
func TestPagePromptFollowsTheRecordedLayout(t *testing.T) {
	t.Parallel()
	panels := []comic.Panel{
		{ID: "p1", Shot: "close-up"}, {ID: "p2", Shot: "close-up"},
		{ID: "p3"}, {ID: "p4"}, {ID: "p5"},
	}
	layout := comic.PageLayout{Page: 1, Tiers: []comic.LayoutTier{
		{Height: 3, Slots: []comic.LayoutSlot{{PanelID: "p1", Width: 6}, {PanelID: "p2", Width: 4}}},
		{Height: 2, Slots: []comic.LayoutSlot{{PanelID: "p3"}, {PanelID: "p4"}, {PanelID: "p5"}}},
	}}
	got := placementsFor(layout, panels)
	want := []panelPlacement{
		{Tier: 1, Tiers: 2, Column: columnRight, Width: 60, Height: 60},
		{Tier: 1, Tiers: 2, Column: columnLeft, Width: 40, Height: 60},
		{Tier: 2, Tiers: 2, Column: columnRight, Width: 34, Height: 40},
		{Tier: 2, Tiers: 2, Column: columnCenter, Width: 33, Height: 40},
		{Tier: 2, Tiers: 2, Column: columnLeft, Width: 33, Height: 40},
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("panel %d = %+v, want %+v", i+1, got[i], want[i])
		}
	}

	_, user, _, err := testPagePrompt(t).BuildPage(&ports.PagePromptData{Panels: panels, Characters: testCharacters(t), Layout: &layout})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(user, "PANEL 4 = CENTER, 33% of the width") || !strings.Contains(user, "TIER 1 (60% of the page height)") {
		t.Errorf("the prompt does not place the panels as recorded:\n%s", user)
	}

	// A layout that no longer covers the page's panels is planned again rather than trusted.
	stale := comic.PageLayout{Tiers: []comic.LayoutTier{{Slots: []comic.LayoutSlot{{PanelID: "p1"}}}}}
	if got := placementsFor(stale, panels); len(got) != len(panels) || got[4].Tier == 0 {
		t.Errorf("stale layout placements = %+v, want a fresh plan for every panel", got)
	}
}

// The kit plans a generated chapter's layouts with this service's weights, so its plan is
// the one the page prompt would make without it.
func TestKitPlanWithOurWeightsMatchesThePromptsPlan(t *testing.T) {
	t.Parallel()
	panels := []comic.Panel{
		{ID: "a", Shot: "wide", Setting: "street"},
		{ID: "b", Shot: "close-up", Setting: "street"},
		{ID: "c", Shot: "medium", Setting: "street", Dialogues: []comic.DialogueLine{{Text: "x"}, {Text: "y"}}},
		{ID: "d", Shot: "close-up", Setting: "room"},
		{ID: "e", Setting: "room", Dialogues: []comic.DialogueLine{{Text: "!", Kind: comic.DialogueKindShout}}},
	}
	ids := []string{"a", "b", "c", "d", "e"}
	weights := make([]float64, len(panels))
	for i := range panels {
		var prev *comic.Panel
		if i > 0 {
			prev = &panels[i-1]
		}
		weights[i] = PanelWeigher{}.PanelWeight(&panels[i], prev, i == len(panels)-1)
	}
	fromKit := placementsFor(comic.PlanPageLayout(1, ids, weights), panels)
	direct := planPageLayout(panels)
	for i := range direct {
		if fromKit[i] != direct[i] {
			t.Errorf("panel %d: kit plan %+v, prompt plan %+v", i+1, fromKit[i], direct[i])
		}
	}
}
