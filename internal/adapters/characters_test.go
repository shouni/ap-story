package adapters

import (
	"context"
	"strings"
	"testing"

	"github.com/shouni/go-remote-io/remoteio"
	"github.com/shouni/go-remote-io/remoteio/memio"
)

func TestLoadCharactersFallsBackToDefaultWhenPathEmpty(t *testing.T) {
	t.Parallel()

	characters, err := LoadCharacters(context.Background(), nil, "")
	if err != nil {
		t.Fatalf("LoadCharacters with empty path failed: %v", err)
	}
	if characters.Current().Len() == 0 {
		t.Fatal("LoadCharacters with empty path returned no characters, want embedded defaults")
	}
	if characters.Current().GetCharacter("zundamon") == nil {
		t.Error("expected embedded default characters to include zundamon")
	}
	if changed, err := characters.Reload(context.Background()); changed || err != nil {
		t.Errorf("Reload() on the embedded roster = (%v, %v), want (false, nil)", changed, err)
	}
}

// An edited characters.json is picked up by the next reload, and a broken edit keeps the last good
// roster instead of stopping the service; only the first load is strict.
func TestLoadCharactersReloadsAnEditedFile(t *testing.T) {
	t.Parallel()

	const path = "gs://bucket/config/characters.json"
	ctx := context.Background()
	h := memio.New(memio.WithScheme(remoteio.SchemeGCS))
	store := remoteio.NewStore(h)
	write := func(body string) {
		t.Helper()
		if err := store.Write(ctx, path, strings.NewReader(body)); err != nil {
			t.Fatalf("write: %v", err)
		}
	}

	if _, err := LoadCharacters(ctx, store, path); err == nil {
		t.Fatal("LoadCharacters on a missing file succeeded, want the startup error")
	}

	write(`[{"id":"metan","name":"Metan","visual_cues":["purple hair"]}]`)
	characters, err := LoadCharacters(ctx, store, path)
	if err != nil {
		t.Fatalf("LoadCharacters: %v", err)
	}
	before := characters.Current()

	write(`[{"id":"metan","name":"Metan","visual_cues":["purple hair"],"sheets":{"outfit":"gs://bucket/metan-outfit.png"}}]`)
	if changed, err := characters.Reload(ctx); err != nil || !changed {
		t.Fatalf("Reload() = (%v, %v), want (true, nil)", changed, err)
	}
	if got := characters.Current().GetCharacter("metan").SheetURL("outfit"); got != "gs://bucket/metan-outfit.png" {
		t.Errorf("outfit sheet after reload = %q", got)
	}
	if before.GetCharacter("metan").SheetURL("outfit") != "" {
		t.Error("a snapshot taken before the reload changed")
	}

	good := characters.Current()
	write(`[{"id":"metan"`)
	if _, err := characters.Reload(ctx); err == nil {
		t.Error("Reload() of a broken file returned no error")
	}
	if characters.Current() != good {
		t.Error("a broken file replaced the last good roster")
	}
}
