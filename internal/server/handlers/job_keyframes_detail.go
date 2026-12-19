package handlers

import (
	kitcomic "github.com/shouni/go-comic-kit/comic"
)

// keyframeCut is one cut on the keyframe detail page.
type keyframeCut struct {
	PanelID      string
	CutID        string
	Shot         string
	Setting      string
	VisualAnchor string
	Characters   []kitcomic.PanelCharacter
	ImageURL     string
}

// keyframesDetailData is the data passed to the keyframes_detail.html template.
type keyframesDetailData struct {
	JobID       string
	Title       string
	UpdatedAt   string
	AspectRatio string
	StyleMode   string
	Cast        []string
	Cuts        []keyframeCut
	// ColumnClass / RatioClass size each card to the set's ratio: wide stills two to a row, vertical ones four.
	ColumnClass string
	RatioClass  string
	// PendingCuts counts the cuts not drawn yet; each is one billed image.
	PendingCuts int
	ImageModels []selectOption
}

// buildKeyframesDetailData converts a keyframe set's state into the detail page's display data.
func (h *Handler) buildKeyframesDetailData(jobID string, state *kitcomic.MangaState) keyframesDetailData {
	data := keyframesDetailData{
		JobID:       jobID,
		Title:       state.Title,
		AspectRatio: state.AspectRatio,
		StyleMode:   state.StyleMode,
		Cast:        state.Cast,
		ImageModels: modelOptions(h.imageModels, state.ImageModel),
	}
	data.ColumnClass, data.RatioClass = cutLayout(state.AspectRatio)
	if !state.UpdatedAt.IsZero() {
		data.UpdatedAt = state.UpdatedAt.Format("2006-01-02 15:04 MST")
	}
	for _, p := range state.Panels {
		cut := keyframeCut{
			PanelID:      p.ID,
			CutID:        p.SourceID,
			Shot:         p.Shot,
			Setting:      p.Setting,
			VisualAnchor: p.VisualAnchor,
			Characters:   p.Characters,
		}
		if p.Generation != nil {
			cut.ImageURL = h.comicImageWebPath(jobID, p.Generation.ImageURL)
		} else {
			data.PendingCuts++
		}
		data.Cuts = append(data.Cuts, cut)
	}
	return data
}

// cutLayout returns the Bootstrap column class and the ratio class for a set's aspect ratio.
func cutLayout(aspectRatio string) (column, ratio string) {
	switch aspectRatio {
	case "9:16":
		return "col-6 col-md-4 col-xl-3", "ratio-9x16"
	case "3:4":
		return "col-6 col-md-4 col-xl-3", "ratio-3x4"
	case "1:1":
		return "col-12 col-sm-6 col-lg-4", "ratio-1x1"
	default: // 16:9, the default ratio of a keyframe set
		return "col-12 col-lg-6", "ratio-16x9"
	}
}
