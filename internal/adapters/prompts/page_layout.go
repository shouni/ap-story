package prompts

import (
	"cmp"
	"slices"
	"strings"

	"github.com/shouni/go-comic-kit/comic"
	"github.com/shouni/go-comic-kit/ports"
)

// The position within a tier. Pages read right to left, so lower-numbered panels go on the right.
const (
	columnFull   = "FULL"
	columnRight  = "RIGHT"
	columnCenter = "CENTER"
	columnLeft   = "LEFT"
)

// panelPlacement is the placement of one panel. Tier is the 1-based tier number.
type panelPlacement struct {
	Tier   int
	Tiers  int
	Column string
	Width  int // width within the tier (%)
	Height int // the tier's height relative to the page height (%)
}

// tierView groups by tier. Panels holds the panels' positions (0-based) from right to left.
type tierView struct {
	Number int
	Height int
	Panels []int
}

// planPageLayout decides the page's tier layout from the panels' content.
//
// Long shots, shouts, scene changes and panels with many speech bubbles ask for more area, and are packed into tiers.
// With a uniform two-column grid, the wide panel that always opens a chapter is squashed to half width,
// and the silent close-ups meant to make a pause sit at the same size as the key panels.
//
// The geometry is go-comic-kit's (comic.PlanPageLayoutFor, which keeps the script's
// feature panel (大ゴマ) mark, which the kit also runs when a chapter
// is written, with PanelWeigher's weights); this side owns only what a shot is called and how
// much it weighs. A page whose layout the kit hands over (PagePromptData.Layout) is placed by
// that layout instead (placementsFor).
func planPageLayout(panels []comic.Panel) []panelPlacement {
	weights := panelWeights(panels)
	planned := make([]comic.LayoutPanel, len(panels))
	for i := range panels {
		planned[i] = comic.LayoutPanel{ID: panels[i].ID, Weight: weights[i], Feature: panels[i].Feature}
	}
	return placementsFor(comic.PlanPageLayoutFor(0, planned, comic.DefaultPageAspect), panels)
}

// panelWeights weighs every panel of a page, in order.
func panelWeights(panels []comic.Panel) []float64 {
	weights := make([]float64, len(panels))
	for i := range panels {
		var prev *comic.Panel
		if i > 0 {
			prev = &panels[i-1]
		}
		weights[i] = panelWeight(&panels[i], prev, i == len(panels)-1)
	}
	return weights
}

// placementsFor turns a tier layout into one placement per panel, in the panels' order.
// Widths within a tier and the tiers' heights become percentages that total 100. A layout that
// does not cover exactly these panels (a page edited since it was planned) is planned again.
func placementsFor(layout comic.PageLayout, panels []comic.Panel) []panelPlacement {
	index := make(map[string]int, len(panels))
	for i := range panels {
		index[panels[i].ID] = i
	}
	out := make([]panelPlacement, len(panels))
	placed := 0
	heights := make([]float64, len(layout.Tiers))
	for t, tier := range layout.Tiers {
		heights[t] = evenIfZero(tier.Height)
	}
	tierPct := percentages(heights)
	for t, tier := range layout.Tiers {
		widths := make([]float64, len(tier.Slots))
		for s, slot := range tier.Slots {
			widths[s] = evenIfZero(slot.Width)
		}
		widthPct := percentages(widths)
		for s, slot := range tier.Slots {
			i, ok := index[slot.PanelID]
			if !ok || out[i].Tier != 0 {
				return planPageLayout(panels)
			}
			out[i] = panelPlacement{
				Tier:   t + 1,
				Tiers:  len(layout.Tiers),
				Column: columnOf(s, len(tier.Slots)),
				Width:  widthPct[s],
				Height: tierPct[t],
			}
			placed++
		}
	}
	if placed != len(panels) {
		return planPageLayout(panels)
	}
	if len(panels) == 1 {
		out[0] = panelPlacement{Tier: 1, Tiers: 1, Column: columnFull, Width: 100, Height: 100}
	}
	return out
}

// evenIfZero reads a layout weight: 0 means an even share.
func evenIfZero(w float64) float64 {
	if w <= 0 {
		return 1
	}
	return w
}

// percentages rounds relative weights to whole percentages totalling 100, the remainder going
// to the largest fractional parts. Weights that are already whole percentages (a planned
// layout's) come back unchanged.
func percentages(weights []float64) []int {
	if len(weights) == 0 {
		return nil
	}
	sum := 0.0
	for _, w := range weights {
		sum += w
	}
	pct := make([]int, len(weights))
	frac := make([]float64, len(weights))
	assigned := 0
	for i, w := range weights {
		exact := w / sum * 100
		pct[i] = int(exact)
		frac[i] = exact - float64(pct[i])
		assigned += pct[i]
	}
	order := make([]int, len(weights))
	for i := range order {
		order[i] = i
	}
	slices.SortStableFunc(order, func(a, b int) int { return cmp.Compare(frac[b], frac[a]) })
	for i := 0; assigned < 100; i++ {
		pct[order[i%len(order)]]++
		assigned++
	}
	return pct
}

// mirrorColumns swaps left and right in place, for a page read left to right. The plan itself
// (which panels share a tier, and their sizes) does not depend on the reading direction.
func mirrorColumns(layout []panelPlacement) {
	for i := range layout {
		switch layout[i].Column {
		case columnRight:
			layout[i].Column = columnLeft
		case columnLeft:
			layout[i].Column = columnRight
		}
	}
}

// groupTiers regroups the placements by tier (for the placement-map output).
func groupTiers(layout []panelPlacement) []tierView {
	if len(layout) == 0 {
		return nil
	}
	views := make([]tierView, layout[0].Tiers)
	for i, p := range layout {
		v := &views[p.Tier-1]
		v.Number, v.Height = p.Tier, p.Height
		v.Panels = append(v.Panels, i)
	}
	return views
}

// columnOf decides the side from the position within the tier. A tier with one panel is full
// width; a provided script's three-panel tier has a center panel.
func columnOf(pos, inTier int) string {
	switch {
	case inTier == 1:
		return columnFull
	case pos == 0:
		return columnRight
	case pos == inTier-1:
		return columnLeft
	default:
		return columnCenter
	}
}

// PanelWeigher hands go-comic-kit this service's panel weights (ports.PanelWeigher), so the
// layout the kit plans when a chapter is written is the one the page prompt would plan.
type PanelWeigher struct{}

var _ ports.PanelWeigher = PanelWeigher{}

// PanelWeight returns how much area a panel wants (see panelWeight).
func (PanelWeigher) PanelWeight(panel, previous *comic.Panel, last bool) float64 {
	return panelWeight(panel, previous, last)
}

// panelWeight is the area a panel wants. A panel with no staging is 1.0, adjusted up or down from there.
func panelWeight(panel, prev *comic.Panel, isLast bool) float64 {
	weight := 1.0
	lines := countSpokenLines(panel)

	switch {
	case isWideShot(panel.Shot):
		weight += 1.2
	case isCloseShot(panel.Shot) && lines == 0:
		weight -= 0.4 // a silent close-up makes a pause, so it can be small
	}
	if hasImpactLine(panel) {
		weight += 0.6
	}
	if lines > 1 {
		weight += 0.3 * float64(lines-1) // more speech bubbles hide more of the art and need the width
	}
	if prev != nil && panel.Setting != "" && !strings.EqualFold(panel.Setting, prev.Setting) {
		weight += 0.4 // a scene change needs room to show where it moved to
	}
	if isLast {
		weight += 0.5 // the last panel on a page pulls into the next
	}
	return weight
}

// isWideShot / isCloseShot pick up the script's shot (close-up / medium / wide / bird's-eye)
// including spelling variants. The script allows free text, so a prefix match would miss some.
func isWideShot(shot string) bool {
	return containsAny(shot, "wide", "bird", "establish", "long shot", "aerial", "俯瞰", "引き")
}

func isCloseShot(shot string) bool {
	return containsAny(shot, "close", "bust", "アップ", "寄り")
}

func containsAny(s string, keywords ...string) bool {
	lower := strings.ToLower(s)
	for _, kw := range keywords {
		if strings.Contains(lower, kw) {
			return true
		}
	}
	return false
}

// hasImpactLine reports whether the panel contains a shout or a sound effect.
func hasImpactLine(panel *comic.Panel) bool {
	for _, line := range panel.Dialogues {
		if strings.TrimSpace(line.Text) == "" {
			continue
		}
		if line.Kind == comic.DialogueKindShout || line.Kind == comic.DialogueKindSFX {
			return true
		}
	}
	return false
}
