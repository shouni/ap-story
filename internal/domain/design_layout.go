package domain

import (
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"
)

// Design sheet layouts (Task.Layout for generate_design_sheet).
//
// The turnaround and the single pose are identity anchors: full body only, because insets and
// detached parts on an anchor made the model split or fuse figures. The other three are the
// supplementary sheets go-character-kit keeps by kind (`sheets` in characters.json), so their
// values are the kit's kind names: one sheet each, beside the anchor rather than on it.
// The portrait is one calm, front-facing head-and-shoulders picture: the face reference that a
// video tool's character slot asks for beside the full-body one. It is not a kit kind, because no
// roster reader attaches it yet; it is generated, checked and used by hand.
const (
	DesignLayoutTurnaround  = ""            // front, side and back, full body (the default)
	DesignLayoutSingle      = "single"      // one front-facing full-body pose (ports.DesignLayoutSingleView)
	DesignLayoutExpressions = "expressions" // the same face in several moods, head and shoulders
	DesignLayoutOutfit      = "outfit"      // the costume, front and back, full body
	DesignLayoutParts       = "parts"       // accessories and props laid out singly, no person
	DesignLayoutPortrait    = "portrait"    // one calm front-facing face, head and shoulders
)

// DesignLayouts lists every accepted layout, in the order the form offers them.
var DesignLayouts = []string{
	DesignLayoutTurnaround, DesignLayoutSingle, DesignLayoutExpressions, DesignLayoutOutfit, DesignLayoutParts,
	DesignLayoutPortrait,
}

// Limits of Task.Expressions. One expression is a portrait, not a sheet, and more than six make
// the faces too small to tell a restrained smile from a relaxed one.
const (
	MinExpressions     = 2
	MaxExpressions     = 6
	MaxExpressionRunes = 400
)

// validateExpressions checks the expressions of an expression sheet. They are refused with any
// other layout, where they would be ignored and the wrong sheet paid for.
func validateExpressions(layout string, expressions []string) error {
	if len(expressions) == 0 {
		return nil
	}
	if layout != DesignLayoutExpressions {
		return fmt.Errorf("expressions can only be given with layout %q (got %q)", DesignLayoutExpressions, layout)
	}
	if len(expressions) < MinExpressions || len(expressions) > MaxExpressions {
		return fmt.Errorf("expressions must have %d to %d entries (got %d)", MinExpressions, MaxExpressions, len(expressions))
	}
	for i, e := range expressions {
		if strings.TrimSpace(e) == "" {
			return fmt.Errorf("expressions[%d] is empty", i)
		}
		if n := utf8.RuneCountInString(e); n > MaxExpressionRunes {
			return fmt.Errorf("expressions[%d] is %d characters long (at most %d)", i, n, MaxExpressionRunes)
		}
	}
	return nil
}

// IsSupplementaryDesignLayout reports whether the layout is one of the supplementary sheets
// (expressions, outfit, parts) rather than an identity anchor.
func IsSupplementaryDesignLayout(layout string) bool {
	return layout == DesignLayoutExpressions || layout == DesignLayoutOutfit || layout == DesignLayoutParts
}

// isSingleCharacterDesignLayout reports whether the layout is drawn for one character at a time:
// the supplementary sheets and the portrait.
func isSingleCharacterDesignLayout(layout string) bool {
	return IsSupplementaryDesignLayout(layout) || layout == DesignLayoutPortrait
}

// validateDesignLayout refuses an unknown layout, and a one-character layout for more than one
// character. An unknown value used to fall through to the turnaround silently, so a typo cost a
// generation of the wrong sheet. Expressions, parts or a portrait for several characters at once
// would put their faces or accessories side by side, which is how features get mixed between characters.
func validateDesignLayout(layout string, characters int) error {
	if !slices.Contains(DesignLayouts, layout) {
		return fmt.Errorf("unknown layout %q (use one of: turnaround (empty), single, expressions, outfit, parts, portrait)", layout)
	}
	if isSingleCharacterDesignLayout(layout) && characters != 1 {
		return fmt.Errorf("layout %q is drawn for one character at a time (got %d)", layout, characters)
	}
	return nil
}
