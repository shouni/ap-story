package domain

import (
	"strings"
	"testing"

	characterkit "github.com/shouni/go-character-kit/character"
	"github.com/shouni/go-comic-kit/ports"
)

// The layout values are the kit's: "single" is go-comic-kit's single view, and the supplementary
// sheets are named like go-character-kit's sheet kinds, so a generated sheet goes into the
// characters.json `sheets` entry of the same name.
func TestDesignLayoutsMatchTheKits(t *testing.T) {
	t.Parallel()

	if DesignLayoutSingle != ports.DesignLayoutSingleView {
		t.Errorf("DesignLayoutSingle = %q, want go-comic-kit's %q", DesignLayoutSingle, ports.DesignLayoutSingleView)
	}
	kinds := characterkit.SheetKinds()
	for _, layout := range []string{DesignLayoutExpressions, DesignLayoutOutfit, DesignLayoutParts} {
		found := false
		for _, kind := range kinds {
			if kind == layout {
				found = true
			}
		}
		if !found {
			t.Errorf("layout %q is not a go-character-kit sheet kind %v", layout, kinds)
		}
	}
}

func TestDesignSheetLayoutValidation(t *testing.T) {
	t.Parallel()

	task := func(layout string, ids ...string) *Task {
		return &Task{Command: TaskCommandGenerateDesignSheet, JobID: "c-20261112-120000-0123456789ab", CharacterIDs: ids, Layout: layout}
	}
	for _, layout := range DesignLayouts {
		if err := task(layout, "mio").ValidateSubmission(); err != nil {
			t.Errorf("layout %q for one character: %v", layout, err)
		}
	}
	if err := task("", "mio", "toma").ValidateSubmission(); err != nil {
		t.Errorf("turnaround for two characters: %v", err)
	}
	if err := task("part", "mio").ValidateSubmission(); err == nil || !strings.Contains(err.Error(), "unknown layout") {
		t.Errorf("typo'd layout: err = %v, want unknown layout", err)
	}
	if err := task(DesignLayoutExpressions, "mio", "toma").ValidateSubmission(); err == nil ||
		!strings.Contains(err.Error(), "one character at a time") {
		t.Errorf("expressions for two characters: err = %v, want one character at a time", err)
	}
	if err := task(DesignLayoutPortrait, "mio", "toma").ValidateSubmission(); err == nil ||
		!strings.Contains(err.Error(), "one character at a time") {
		t.Errorf("portrait for two characters: err = %v, want one character at a time", err)
	}
}

func TestExpressionsValidation(t *testing.T) {
	t.Parallel()

	faces := func(n int) []string {
		out := make([]string, n)
		for i := range out {
			out[i] = "tired, eyelids lowered"
		}
		return out
	}
	tests := []struct {
		name        string
		layout      string
		expressions []string
		wantErr     string
	}{
		{"omitted", DesignLayoutExpressions, nil, ""},
		{"fewest", DesignLayoutExpressions, faces(MinExpressions), ""},
		{"most", DesignLayoutExpressions, faces(MaxExpressions), ""},
		{"longest", DesignLayoutExpressions, []string{"calm", strings.Repeat("あ", MaxExpressionRunes)}, ""},
		{"one", DesignLayoutExpressions, faces(1), "2 to 6"},
		{"too many", DesignLayoutExpressions, faces(MaxExpressions + 1), "2 to 6"},
		{"empty entry", DesignLayoutExpressions, []string{"calm", " "}, "expressions[1] is empty"},
		{"too long", DesignLayoutExpressions, []string{"calm", strings.Repeat("あ", MaxExpressionRunes+1)}, "at most 400"},
		{"another layout", DesignLayoutPortrait, faces(2), "only be given with layout"},
		{"turnaround", DesignLayoutTurnaround, faces(2), "only be given with layout"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			err := Task{
				Command: TaskCommandGenerateDesignSheet, JobID: "c-20261112-120000-0123456789ab",
				CharacterIDs: []string{"mio"}, Layout: tt.layout, Expressions: tt.expressions,
			}.ValidateSubmission()
			if tt.wantErr == "" {
				if err != nil {
					t.Errorf("err = %v, want none", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Errorf("err = %v, want %q", err, tt.wantErr)
			}
		})
	}
}
