package adapters

import (
	"context"
	"fmt"
	"io"

	"github.com/shouni/go-character-kit/assets"
	characterkit "github.com/shouni/go-character-kit/character"
	"github.com/shouni/go-remote-io/remoteio"
)

// LoadCharacters loads the character definitions from CHARACTERS_JSON_PATH (a GCS URI or a
// local path). They are loaded at run time rather than embedded (go:embed) so that adding or
// updating a character needs no redeploy.
// When path is empty, go-character-kit's embedded default character definitions are used.
//
// The returned Live reloads from path when its Watch runs (the builder starts it); the embedded
// roster never changes, so it is wrapped with NewLive and never reloads. This first load is
// strict: a file that cannot be read or parsed stops startup. Later reloads keep the last good
// roster instead (go-character-kit's Live).
func LoadCharacters(ctx context.Context, reader remoteio.Reader, path string) (*characterkit.Live, error) {
	if path == "" {
		characters, err := assets.LoadCharacters()
		if err != nil {
			return nil, fmt.Errorf("failed to load the default character definitions: %w", err)
		}
		return characterkit.NewLive(characters), nil
	}

	live, err := characterkit.LoadLive(ctx, charactersSource(reader, path))
	if err != nil {
		return nil, fmt.Errorf("failed to load characters.json (%s): %w", path, err)
	}
	return live, nil
}

// charactersSource reads characters.json at path on every call. Deciding whether it changed
// (identical bytes are not parsed again) is go-character-kit's job.
func charactersSource(reader remoteio.Reader, path string) characterkit.Source {
	return func(ctx context.Context) ([]byte, error) {
		rc, err := reader.Open(ctx, path)
		if err != nil {
			return nil, fmt.Errorf("failed to open characters.json (%s): %w", path, err)
		}
		defer func() { _ = rc.Close() }()

		data, err := io.ReadAll(rc)
		if err != nil {
			return nil, fmt.Errorf("failed to read characters.json (%s): %w", path, err)
		}
		return data, nil
	}
}
