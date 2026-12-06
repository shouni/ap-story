package domain

import (
	"slices"
	"testing"
)

func indexValues(indices []*int) []int {
	out := make([]int, len(indices))
	for i, p := range indices {
		out[i] = -1
		if p != nil {
			out[i] = *p
		}
	}
	return out
}

func TestLyricLineIndices(t *testing.T) {
	t.Parallel()
	manuscript := "[Verse]\n  first line \nsecond line\n\n[Chorus]\nhook\nsecond line\nhook\n"

	for name, tc := range map[string]struct {
		lyrics []string
		want   []int
	}{
		"in order, trimmed":         {lyrics: []string{"first line", " second line"}, want: []int{1, 2}},
		"repeat follows the cursor": {lyrics: []string{"hook", "second line", "hook"}, want: []int{5, 6, 7}},
		"falls back to the start":   {lyrics: []string{"hook", "hook", "first line"}, want: []int{5, 7, 1}},
		"no match and blank":        {lyrics: []string{"first lin", "", "Hook"}, want: []int{-1, -1, -1}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if got := indexValues(LyricLineIndices(manuscript, tc.lyrics)); !slices.Equal(got, tc.want) {
				t.Errorf("indices = %v, want %v", got, tc.want)
			}
		})
	}

	if got := LyricLineIndices("", []string{"hook"}); got[0] != nil {
		t.Error("an empty manuscript matched a line")
	}
}
