package domain

import (
	"strings"

	"github.com/shouni/gcp-kit/jobstatus"
	kitcomic "github.com/shouni/go-comic-kit/comic"
)

// JobState is a state in a job's lifecycle.
// It is gcp-kit's jobstatus.State.
type JobState = jobstatus.State

const (
	// JobStateQueued means enqueued onto Cloud Tasks, with no worker processing it yet.
	JobStateQueued = jobstatus.StateQueued
	// JobStateRunning means a worker is processing it.
	JobStateRunning = jobstatus.StateRunning
	// JobStateSucceeded means everything up to saving the artifacts has completed.
	JobStateSucceeded = jobstatus.StateSucceeded
	// JobStateFailed means processing failed. story-queue runs at max_attempts = 1, so for this
	// service it is the end of the job.
	JobStateFailed = jobstatus.StateFailed
)

// ErrJobStatusNotFound means the job status has not been recorded yet.
// "No status" is a normal state, not an anomaly (an enqueue not yet recorded, or a job made
// before status recording), so it is a separate error the caller can tell apart from a
// Firestore failure (jobstatus.ErrUnavailable).
//
// Like JobState it points straight at gcp-kit's value, so states and errors come through the
// same package.
var ErrJobStatusNotFound = jobstatus.ErrNotFound

// JobKind says what a job produces. It is the works listing's filter, not the command.
type JobKind string

const (
	// JobKindComic is a work: chapters, script, panels and pages under comics/{jobID}.
	JobKindComic JobKind = "comic"
	// JobKindDesignSheet is a standalone design-sheet generation. Its images live under
	// character/ and are listed per character, never in the works listing.
	JobKindDesignSheet JobKind = "design_sheet"
	// JobKindKeyframes is a set of standalone stills drawn from a cut list (compose_keyframes),
	// under comics/{jobID} like a work but with no pages. It has its own listing
	// (GET /jobs?kind=keyframes), served by the same (kind, queued_at) index as the works.
	JobKindKeyframes JobKind = "keyframes"
)

// ListableJobKinds returns the kinds GET /jobs can list, default first. A design sheet is
// listed per character instead.
func ListableJobKinds() []JobKind { return []JobKind{JobKindComic, JobKindKeyframes} }

// kindOf returns the kind a job submitted with this command has when nothing is recorded yet.
//
// Only a fresh generate_design_sheet is a design-sheet job. The same command also reaches an
// existing work through POST /jobs/{jobID}/regenerate, which is why the kind is decided by the
// first record and carried over afterwards (CarryFrom) instead of being read off the command:
// filtering the listing by command would drop a work from it the moment a sheet was drawn on it.
func kindOf(command TaskCommand) JobKind {
	switch command {
	case TaskCommandGenerateDesignSheet:
		return JobKindDesignSheet
	case TaskCommandComposeKeyframes:
		return JobKindKeyframes
	default:
		return JobKindComic
	}
}

// JobStatus is a job's progress plus the headline the works listing shows.
//
// The status lives in Firestore (gcp-kit's jobstatus), one document per job in the ap-story
// collection, and the listing is a query over these documents. So everything a listing row
// shows has to be on the document: a row costs no read of comic_state.json. The headline
// fields below (Kind, StyleMode and the counts, plus Title on jobstatus.Status) exist for that.
//
// The common fields (JobID, State, Attempts and so on) and IsTerminal belong to jobstatus.Status.
// It is embedded, so both the Firestore document and the JSON stay flat. Do not drop the firestore
// tags: without them the stored names become the Go identifiers, which the queries and the
// infrastructure's indexes do not use.
type JobStatus struct {
	jobstatus.Status
	// OutputDir is the GCS URI that holds the artifacts.
	OutputDir string `json:"output_dir,omitempty" firestore:"output_dir,omitempty"`
	// Kind says whether the job is a work or a standalone design sheet. The works listing
	// filters on it (kind == "comic", ordered by queued_at), which needs a composite index.
	Kind JobKind `json:"kind,omitempty" firestore:"kind,omitempty"`
	// StyleMode is the art style the work records. Known at submission for compose_comic,
	// otherwise carried over and refreshed from the state when a run ends.
	StyleMode string `json:"style_mode,omitempty" firestore:"style_mode,omitempty"`
	// The counts are known only after a run, so the worker writes them from the state it ends
	// with (ApplyState), on success and on failure alike: a run that failed on panel 40 of 64 has
	// saved those 40 (savePartialResults), and the row should say so.
	ChapterCount int `json:"chapter_count,omitzero" firestore:"chapter_count,omitempty"`
	PanelCount   int `json:"panel_count,omitzero" firestore:"panel_count,omitempty"`
	PageCount    int `json:"page_count,omitzero" firestore:"page_count,omitempty"`
}

// NewJobStatus builds this record's status from the task.
//
// It is the one mapping from a Task to a status document. The web side writes queued with it
// and the worker writes running / succeeded / failed with it, and each write replaces the whole
// document. With two constructions, a headline added on one side only would be blanked at the
// next transition, and nothing would fail to compile (TestRunningRecordKeepsEveryQueuedHeadline).
// What the task does not carry comes from the previous record through CarryFrom.
func NewJobStatus(task Task, state JobState) JobStatus {
	var status JobStatus
	status.JobID = task.JobID
	status.Command = string(task.Command)
	status.State = state
	status.Kind = kindOf(task.Command)
	// Only the compose commands decide the style; every later job reads it from the state. A
	// generate_design_sheet's style is the sheet's, not a work's, so it is not a headline.
	switch task.Command {
	case TaskCommandComposeComic:
		status.StyleMode = task.StyleMode
	case TaskCommandComposeKeyframes, TaskCommandComposeComicScript:
		// The caller names the set or the work, so the row has its title from the moment it is queued.
		status.StyleMode = task.StyleMode
		status.Title = strings.TrimSpace(task.Title)
	}
	return status
}

// CarryFrom takes from the previous record what this construction cannot know.
//
// The kind is the first record's and never changes (see kindOf). Every other headline is
// carried only when this record left it empty, so a value found by this run wins.
// jobstatus.Recorder carries the common fields (Attempts, QueuedAt, Title, Command) by itself.
func (s *JobStatus) CarryFrom(prev *JobStatus) {
	if prev == nil {
		return
	}
	if prev.Kind != "" {
		s.Kind = prev.Kind
	}
	if s.OutputDir == "" {
		s.OutputDir = prev.OutputDir
	}
	if s.StyleMode == "" {
		s.StyleMode = prev.StyleMode
	}
	if s.ChapterCount == 0 && s.PanelCount == 0 && s.PageCount == 0 {
		s.ChapterCount = prev.ChapterCount
		s.PanelCount = prev.PanelCount
		s.PageCount = prev.PageCount
	}
}

// ApplyState writes the headline the state carries onto the record.
//
// The counts are replaced together rather than filled field by field: duplicate_comic drops
// the pages, and a page count of zero is then the truth, not a gap to fill from before.
// An empty title leaves the recorded one, as markSucceeded always did.
func (s *JobStatus) ApplyState(state *kitcomic.MangaState) {
	if state == nil {
		return
	}
	if title := strings.TrimSpace(state.Title); title != "" {
		s.Title = title
	}
	if state.StyleMode != "" {
		s.StyleMode = state.StyleMode
	}
	s.ChapterCount = len(state.Chapters)
	s.PanelCount = len(state.Panels)
	s.PageCount = len(state.Pages)
}
