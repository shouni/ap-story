package pipeline

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/shouni/go-comic-kit/comic"

	"github.com/shouni/ap-story/internal/domain"
)

// The worker rewrites the whole status document at every transition, and the document is the
// works listing's row. A headline the queued record has and running drops would blank the row
// while the job runs, and nothing fails to compile. Both sides go through domain.NewJobStatus
// and CarryFrom; this compares what they write, field by field.
func TestRunningRecordKeepsEveryQueuedHeadline(t *testing.T) {
	t.Parallel()

	queuedAt := time.Date(2026, 12, 6, 3, 0, 0, 0, time.UTC)
	var finished domain.JobStatus
	finished.JobID = statusTestJobID
	finished.Command = string(domain.TaskCommandComposeComic)
	finished.State = domain.JobStateSucceeded
	finished.Title = "夜明けのデプロイ"
	finished.Attempts = 1
	finished.QueuedAt = queuedAt
	finished.Kind = domain.JobKindComic
	finished.OutputDir = "gs://bucket/comics/" + statusTestJobID
	finished.StyleMode = "cel_graphic"
	finished.ChapterCount, finished.PanelCount, finished.PageCount = 2, 12, 3

	task := domain.Task{Command: domain.TaskCommandRenderComic, JobID: statusTestJobID}

	// The web side's queued record (handlers.recordQueuedStatus), built the same way.
	queued := domain.NewJobStatus(task, domain.JobStateQueued)
	queued.CarryOver(finished.Status)
	queued.CarryFrom(&finished)
	queued.Attempts = 0

	// Every headline the listing draws must be on the queued document; comparing queued with
	// running alone would miss one that neither side writes.
	want := finished
	want.Command = string(task.Command)
	want.State = domain.JobStateQueued
	want.Attempts = 0
	if queued != want {
		t.Fatalf("queued record = %+v\nwant %+v", queued, want)
	}

	store := newFakeJobStatusStore()
	store.statuses[statusTestJobID] = queued
	done, err := newStatusRecorder(store).begin(context.Background(), &task, finished.OutputDir)
	if err != nil || done {
		t.Fatalf("begin() = %t, %v", done, err)
	}

	running := store.statuses[statusTestJobID]
	if running.State != domain.JobStateRunning || running.Attempts != 1 {
		t.Errorf("running record state = %q, attempts = %d, want running, 1", running.State, running.Attempts)
	}
	// State and attempts differ by design; everything else must match.
	running.State, running.Attempts = queued.State, queued.Attempts
	if running != queued {
		t.Errorf("running record = %+v\nqueued record = %+v", running, queued)
	}
}

// stateStep leaves a state on the context and returns err, like a step that made or loaded one.
type stateStep struct {
	state *comic.MangaState
	err   error
}

func (stateStep) Name() string { return "state" }

func (s stateStep) Execute(_ context.Context, pc *Context) error {
	pc.Manga = s.state
	return s.err
}

func headlineTestState() *comic.MangaState {
	return &comic.MangaState{
		Version:   comic.StateSchemaVersion,
		ID:        statusTestJobID,
		Title:     "  夜明けのデプロイ ",
		StyleMode: "cel_graphic",
		Chapters:  []comic.Chapter{{ID: "ch01"}, {ID: "ch02"}},
		Panels:    []comic.Panel{{ID: "p1"}, {ID: "p2"}, {ID: "p3"}},
		Pages:     []comic.PageArtifact{{PageNumber: 1}},
	}
}

// The listing's counts and title are known only after a run, so the worker writes them from
// the state the run ended with: on success, and on failure too, since savePartialResults has
// saved what was made by then.
func TestOutcomeRecordsTheHeadlineOfTheState(t *testing.T) {
	t.Parallel()

	for name, stepErr := range map[string]error{"succeeded": nil, "failed": errors.New("boom")} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			store := newFakeJobStatusStore()
			runner := newStatusTestRunner(t, store, stateStep{state: headlineTestState(), err: stepErr})
			_ = runner.Execute(context.Background(), statusTestTask())

			final := store.statuses[statusTestJobID]
			if final.Title != "夜明けのデプロイ" || final.StyleMode != "cel_graphic" ||
				final.ChapterCount != 2 || final.PanelCount != 3 || final.PageCount != 1 {
				t.Errorf("record = %+v, want the state's title, style and counts", final)
			}
			if final.Kind != domain.JobKindComic {
				t.Errorf("Kind = %q, want comic", final.Kind)
			}
		})
	}
}

// A copy without pages (duplicate_comic) records zero pages, not the count it carried over.
func TestOutcomeReplacesCountsTogether(t *testing.T) {
	t.Parallel()

	var prev domain.JobStatus
	prev.ChapterCount, prev.PanelCount, prev.PageCount = 2, 3, 4
	next := domain.NewJobStatus(statusTestTask(), domain.JobStateSucceeded)
	next.CarryFrom(&prev)
	state := headlineTestState()
	state.Pages = nil
	next.ApplyState(state)

	if next.PageCount != 0 || next.PanelCount != 3 {
		t.Errorf("counts = %d/%d/%d, want 2/3/0", next.ChapterCount, next.PanelCount, next.PageCount)
	}
}
