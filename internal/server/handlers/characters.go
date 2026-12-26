package handlers

import (
	"log/slog"
	"maps"
	"net/http"
	"slices"
	"sort"

	"github.com/go-chi/chi/v5"

	characterkit "github.com/shouni/go-character-kit/character"
	"github.com/shouni/go-serve-kit/respond"
)

// characterSheetLabels are the screen labels of the supplementary design sheets, by kind. The
// order shown is characterkit.SheetKinds(), so a kind added to the kit appears here with its key
// as the label until it gets one.
//
// outfit is labelled as a separate costume: the full-body reference already shows the everyday
// clothes from three sides, so an outfit sheet that repeats them adds a second, competing
// reference. The slot is for a costume the reference does not show (armor, a stage outfit).
var characterSheetLabels = map[string]struct{ Label, Use string }{
	characterkit.SheetExpressions: {"表情", "顔のアップ、感情を見せるカット"},
	characterkit.SheetOutfit:      {"別の衣装", "参照画像と違う衣装のカット（鎧の姿など）"},
	characterkit.SheetParts:       {"小物", "印になる小物が目立つカット（ヘッドホンなど）"},
	characterkit.SheetParts2:      {"小物 2", "場面によってだけ使う小物のカット（浮かぶ鎧の板など）"},
}

// characterSheetImage is one supplementary design sheet slot passed to character_detail.html.
// ImageURL is empty when the character has no sheet of that kind, and the slot is shown as unregistered.
type characterSheetImage struct {
	Kind     string
	Label    string
	Use      string
	ImageURL string
}

// buildCharacterSheets lists every supplementary sheet kind with the character's sheet, if any.
//
// Every kind is listed, registered or not, so the page shows which pieces of the character are still
// missing. A sheet is usually copied to character-reference/ beside the master reference, but a sheet
// left at its generation path (character/{id}/{jobID}.png) is shown too.
func (h *Handler) buildCharacterSheets(char *characterkit.Character) []characterSheetImage {
	kinds := characterkit.SheetKinds()
	sheets := make([]characterSheetImage, 0, len(kinds))
	for _, kind := range kinds {
		label := characterSheetLabels[kind]
		if label.Label == "" {
			label.Label = kind
		}
		uri := char.SheetURL(kind)
		url := h.characterReferenceWebPath(uri)
		if url == "" {
			url = h.characterImageWebPath(uri)
		}
		sheets = append(sheets, characterSheetImage{Kind: kind, Label: label.Label, Use: label.Use, ImageURL: url})
	}
	return sheets
}

// characterLookImage is one look (how the character is dressed for a particular work) passed to
// character_detail.html. ID is what a request names to draw it. ImageURL is empty when the look has
// no reference image of its own yet.
type characterLookImage struct {
	ID       string
	Name     string
	ImageURL string
	// DropCues / AddCues are the visual cues the look removes from and adds to the character's own,
	// shown as registered so the page never disagrees with what is sent to the model.
	DropCues []string
	AddCues  []string
}

// characterLookID returns the ID that names a character wearing a look, in the form
// go-character-kit's GetCharacter resolves.
func characterLookID(characterID, look string) string {
	return characterID + "@" + look
}

// buildCharacterLooks lists the character's looks by name. The roster is the only record of which
// image a look uses; the generation history does not say which sheet was adopted.
func (h *Handler) buildCharacterLooks(char *characterkit.Character) []characterLookImage {
	looks := make([]characterLookImage, 0, len(char.Looks))
	for _, name := range slices.Sorted(maps.Keys(char.Looks)) {
		look := char.Looks[name]
		uri := look.ReferenceURL
		url := h.characterReferenceWebPath(uri)
		if url == "" {
			url = h.characterImageWebPath(uri)
		}
		looks = append(looks, characterLookImage{
			ID:       characterLookID(char.ID, name),
			Name:     name,
			ImageURL: url,
			DropCues: look.DropCues,
			AddCues:  look.AddCues,
		})
	}
	return looks
}

// referenceAspectOrder is the display order of aspect ratios in character_detail.html.
// 3:4 comes first because panels and pages are generated at that ratio (go-comic-kit's
// layout.PanelAspectRatio / PageAspectRatio). A reference image with the same ratio as the target is
// preferred, so the 3:4 sheet is the one that matters for comic generation.
var referenceAspectOrder = []string{"3:4", "16:9", "9:16", "1:1"}

// characterListItem is one character's data passed to the characters.html template.
type characterListItem struct {
	ID                string
	Name              string
	ThumbnailImageURL string
}

// characterReferenceImage is one master reference image passed to character_detail.html.
type characterReferenceImage struct {
	Label    string
	ImageURL string
}

// characterHistoryImage is one generation record passed to character_detail.html.
type characterHistoryImage struct {
	JobID    string
	ImageURL string
}

// characterDetailHistoryLimit is the maximum number of generation records shown on the detail page.
// Anything beyond it is seen at /characters/{characterID}/history.
const characterDetailHistoryLimit = 12

// characterDetailData is the data passed to the character_detail.html template.
type characterDetailData struct {
	CharacterID string
	Name        string
	// References are the master reference images (the default + per aspect ratio). They are the "reference"
	// look used as generation input, managed separately from the AI-generated design-sheet history.
	References []characterReferenceImage
	// Looks are the ways the character is dressed for particular works. The section is hidden when there are none.
	Looks []characterLookImage
	// Sheets are the supplementary design sheets (expressions, a separate costume, props), one slot per kind.
	// They are attached next to the reference when a cut needs that aspect, so they are shown apart from
	// both the reference and the history.
	Sheets []characterSheetImage
	// History is the AI-generated design-sheet history (newest first, at most characterDetailHistoryLimit items).
	// Sheets generated for several characters together are not shown here
	// (they are recorded only under character/{single character ID}/).
	History []characterHistoryImage
	// HistoryTotal is the total history count before the limit. When it is larger than History,
	// the template links to the page showing everything.
	HistoryTotal int
}

// characterHistoryPageData is the data passed to the character_history.html template.
type characterHistoryPageData struct {
	CharacterID string
	Name        string
	History     []characterHistoryImage
}

// CharacterDesignSheets handles GET /characters/{characterID}/design-sheets and shows
// the whole AI-generated design-sheet history (newest first).
func (h *Handler) CharacterDesignSheets(w http.ResponseWriter, r *http.Request) {
	characterID := chi.URLParam(r, "characterID")
	char := h.roster().GetCharacter(characterID)
	if char == nil {
		http.Error(w, "character not found", http.StatusNotFound)
		return
	}

	history, err := h.buildCharacterHistoryImages(r, characterID)
	if err != nil {
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}

	h.render(w, r, http.StatusOK, "character_history.html", char.Name+" の生成履歴", characterHistoryPageData{
		CharacterID: characterID,
		Name:        char.Name,
		History:     history,
	})
}

// DeleteCharacterDesign handles DELETE /characters/{characterID}/design-sheets/{jobID} and deletes
// one generation record of the character (the image, and the state too for a standalone job).
func (h *Handler) DeleteCharacterDesign(w http.ResponseWriter, r *http.Request) {
	characterID := chi.URLParam(r, "characterID")
	if h.roster().GetCharacter(characterID) == nil {
		respond.Error(w, r, http.StatusNotFound, "character not found")
		return
	}
	jobID := chi.URLParam(r, "jobID")

	if err := h.repository.DeleteCharacterDesign(r.Context(), characterID, jobID); err != nil {
		respond.ServerError(w, r, http.StatusInternalServerError, err, "failed to delete character design",
			"character_id", characterID, "job_id", jobID)
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

// buildCharacterReferences converts the master reference images (the default + per aspect ratio, sorted
// for display) into template data.
func (h *Handler) buildCharacterReferences(referenceURL string, referenceURLs map[string]string) []characterReferenceImage {
	var refs []characterReferenceImage
	if url := h.characterReferenceWebPath(referenceURL); url != "" {
		refs = append(refs, characterReferenceImage{Label: "既定", ImageURL: url})
	}
	aspectRatios := make([]string, 0, len(referenceURLs))
	for ratio := range referenceURLs {
		aspectRatios = append(aspectRatios, ratio)
	}
	sort.Slice(aspectRatios, func(i, j int) bool {
		return referenceAspectIndex(aspectRatios[i]) < referenceAspectIndex(aspectRatios[j])
	})
	for _, ratio := range aspectRatios {
		if url := h.characterReferenceWebPath(referenceURLs[ratio]); url != "" {
			refs = append(refs, characterReferenceImage{Label: ratio, ImageURL: url})
		}
	}
	return refs
}

// buildCharacterHistoryImages converts the generation history (newest first, everything) into template data.
// On a failure it logs and returns an error (the HTTP response is the caller's job).
func (h *Handler) buildCharacterHistoryImages(r *http.Request, characterID string) ([]characterHistoryImage, error) {
	items, err := h.repository.ListCharacterDesignHistory(r.Context(), characterID)
	if err != nil {
		slog.ErrorContext(r.Context(), "failed to list character design history",
			"character_id", characterID, "error", err)
		return nil, err
	}
	history := make([]characterHistoryImage, 0, len(items))
	for _, item := range items {
		history = append(history, characterHistoryImage{
			JobID:    item.JobID,
			ImageURL: h.characterImageWebPath(item.ImageURL),
		})
	}
	return history, nil
}

// referenceAspectIndex returns the position within referenceAspectOrder (unknown ratios go last).
func referenceAspectIndex(ratio string) int {
	for i, r := range referenceAspectOrder {
		if r == ratio {
			return i
		}
	}
	return len(referenceAspectOrder)
}
