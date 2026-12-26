package handlers

import (
	"maps"
	"slices"

	characterkit "github.com/shouni/go-character-kit/character"

	"github.com/shouni/ap-story/internal/domain"
)

// characterSummaryResponse is one character in the response of GET /characters.
// Image URLs are returned as gs:// URIs, as in the state (converting to signed URLs is
// the job of the /characters/reference/* redirect endpoint).
type characterSummaryResponse struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	ReferenceURL string `json:"reference_url,omitempty"`
}

// characterLookResponse is one look (how the character is dressed for a particular work) in the
// response of GET /characters/{characterID}. Images are gs:// URIs.
type characterLookResponse struct {
	// ID ("id@look") is what a request names in place of the character ID to draw this look.
	ID string `json:"id"`
	// ReferenceURL is empty while the look has no image of its own; drawing it then uses the character's images.
	ReferenceURL  string            `json:"reference_url,omitempty"`
	ReferenceURLs map[string]string `json:"reference_urls,omitempty"`
	Sheets        map[string]string `json:"sheets,omitempty"`
	// DropCues / AddCues are the visual cues the look removes from and adds to the character's own.
	DropCues []string `json:"drop_cues,omitempty"`
	AddCues  []string `json:"add_cues,omitempty"`
}

// newCharacterLookResponses lists the character's looks by name.
func newCharacterLookResponses(char *characterkit.Character) []characterLookResponse {
	looks := make([]characterLookResponse, 0, len(char.Looks))
	for _, name := range slices.Sorted(maps.Keys(char.Looks)) {
		look := char.Looks[name]
		looks = append(looks, characterLookResponse{
			ID:            characterLookID(char.ID, name),
			ReferenceURL:  look.ReferenceURL,
			ReferenceURLs: look.ReferenceURLs,
			Sheets:        look.Sheets,
			DropCues:      look.DropCues,
			AddCues:       look.AddCues,
		})
	}
	return looks
}

// characterDetailResponse is the response of GET /characters/{characterID}.
type characterDetailResponse struct {
	ID            string            `json:"id"`
	Name          string            `json:"name"`
	ReferenceURL  string            `json:"reference_url,omitempty"`
	ReferenceURLs map[string]string `json:"reference_urls,omitempty"`
	// Sheets are the supplementary design sheets keyed by kind (expressions / outfit / parts), as gs:// URIs.
	// A caller choosing which images to attach to a generation reads which aspects exist from here.
	Sheets map[string]string `json:"sheets,omitempty"`
	// Looks are the ways the character is dressed for particular works, by name.
	Looks   []characterLookResponse             `json:"looks,omitempty"`
	History []domain.CharacterDesignHistoryItem `json:"history"`
}
