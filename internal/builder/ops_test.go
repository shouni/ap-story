package builder

import (
	"context"
	"testing"

	characterkit "github.com/shouni/go-character-kit/character"
	"github.com/shouni/go-comic-kit/ports"
)

// TestRosterOperationsRebuildOnlyWhenTheRosterChanges pins that go-comic-kit operations follow a
// reloaded characters.json, and that an unchanged roster reuses the same set (and so the same
// call guard) instead of rebuilding per job.
func TestRosterOperationsRebuildOnlyWhenTheRosterChanges(t *testing.T) {
	t.Parallel()

	roster := `[{"id":"metan","name":"Metan","visual_cues":["purple hair"]}]`
	live, err := characterkit.LoadLive(context.Background(), func(context.Context) ([]byte, error) {
		return []byte(roster), nil
	})
	if err != nil {
		t.Fatalf("LoadLive: %v", err)
	}
	var builtFor []*characterkit.Characters
	source := &rosterOperations{
		roster: live,
		build: func(chars *characterkit.Characters) (*ports.Operations, error) {
			builtFor = append(builtFor, chars)
			return &ports.Operations{}, nil
		},
	}

	first, err := source.Operations()
	if err != nil {
		t.Fatalf("Operations: %v", err)
	}
	if again, _ := source.Operations(); again != first {
		t.Error("an unchanged roster rebuilt the operations")
	}
	// Identical bytes keep the roster, so they keep the operations too.
	if _, err := live.Reload(context.Background()); err != nil {
		t.Fatalf("Reload: %v", err)
	}
	if again, _ := source.Operations(); again != first {
		t.Error("a reload of identical bytes rebuilt the operations")
	}

	roster = `[{"id":"metan","name":"Metan","visual_cues":["purple hair"]},{"id":"zundamon","name":"Zundamon","visual_cues":["green hair"]}]`
	if changed, err := live.Reload(context.Background()); err != nil || !changed {
		t.Fatalf("Reload() = (%v, %v), want (true, nil)", changed, err)
	}
	rebuilt, err := source.Operations()
	if err != nil {
		t.Fatalf("Operations: %v", err)
	}
	if rebuilt == first {
		t.Error("a changed roster kept the old operations")
	}
	if len(builtFor) != 2 || builtFor[1].GetCharacter("zundamon") == nil {
		t.Errorf("operations built %d times, want 2, the second for the reloaded roster", len(builtFor))
	}
}
