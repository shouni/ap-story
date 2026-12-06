package domain

import "github.com/shouni/go-utils/paging"

// ComicHistory is the summary of one work shown in the works listing.
//
// Every field comes from the job's status document (JobStatus), so a listing page is one
// Firestore query and reads no comic_state.json.
type ComicHistory struct {
	JobID string `json:"job_id"`
	// Kind is the job's kind (comic or keyframes); a listing holds one kind.
	Kind         JobKind `json:"kind,omitempty"`
	Title        string  `json:"title"`
	StyleMode    string  `json:"style_mode,omitempty"`
	ChapterCount int     `json:"chapter_count"`
	PanelCount   int     `json:"panel_count"`
	PageCount    int     `json:"page_count"`
	// State is the job's progress. The listing shows queued, running and failed works too:
	// a work appears as soon as it is submitted, and one that failed before its outline is
	// exactly the one to delete.
	State     JobState `json:"state,omitempty"`
	CreatedAt string   `json:"created_at,omitempty"`
	UpdatedAt string   `json:"updated_at,omitempty"`
}

// InFlight reports whether the work is queued or running.
func (h ComicHistory) InFlight() bool {
	return h.State == JobStateQueued || h.State == JobStateRunning
}

// Failed reports whether the work's last job failed.
func (h ComicHistory) Failed() bool {
	return h.State == JobStateFailed
}

// PageMeta is the metadata the history list needs for paging.
// It is go-utils' paging.PageMeta, the same type gcp-kit's jobstatus listings return.
type PageMeta = paging.PageMeta

// ComicHistoryPage is a paged history list.
type ComicHistoryPage struct {
	Items []ComicHistory `json:"items"`
	PageMeta
}

// CharacterDesignHistoryItem records one design-sheet generation for a single character.
// It is obtained by listing character/{characterID}/ on GCS directly, without reading
// comic_state.json, so it carries no details such as Seed (only the image and the job ID).
type CharacterDesignHistoryItem struct {
	JobID    string `json:"job_id"`
	ImageURL string `json:"image_url"`
}
