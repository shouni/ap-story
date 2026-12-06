package pipeline

import (
	"context"

	"github.com/shouni/gcp-kit/jobstatus"
	kitcomic "github.com/shouni/go-comic-kit/comic"

	"github.com/shouni/ap-story/internal/domain"
)

// statusRecorder records job status.
//
// The re-run guard, carrying over the common fields and swallowing record failures all live
// in jobstatus.Recorder; this assembles the ap-story record from the task (domain.NewJobStatus,
// the same mapping the web side's queued record uses) and the state a run ends with.
// With no destination configured the pipeline still works; only the recording is skipped.
type statusRecorder struct {
	recorder *jobstatus.Recorder[domain.JobStatus]
}

// newStatusRecorder builds a statusRecorder backed by a domain.JobStatusStore.
// When store is nil, nothing is recorded.
//
// domain.JobStatusStore has the same signature as jobstatus.StatusStore, so it can be passed as
// is. The Recorder asserts the value it holds for jobstatus.Modifier, so the Firestore store
// still runs begin in one transaction through the interface.
func newStatusRecorder(store domain.JobStatusStore) statusRecorder {
	if store == nil {
		return statusRecorder{recorder: jobstatus.NewRecorder[domain.JobStatus](nil)}
	}
	return statusRecorder{recorder: jobstatus.NewRecorder[domain.JobStatus](store)}
}

// begin returns true when the job has already completed; otherwise it records the start of processing
// and returns false. The check and the record use a single read of the previous record, so no other
// delivery can slip in between. The attempt count advances by one here.
//
// When outputDir is empty (the destination could not be resolved), it writes no running, as before,
// and only checks. This keeps a wrong destination out of the record.
//
// When the state cannot be read it returns an error and records nothing. The caller should return the
// error as is and leave it to Cloud Tasks redelivery. Falling to "not completed" here would rebuild a
// completed job and incur the very cost this guard exists to prevent; falling to "completed" would ACK
// an unfinished job along with its task, and it would never run again.
func (s statusRecorder) begin(ctx context.Context, task *domain.Task, outputDir string) (bool, error) {
	if task == nil {
		return false, nil
	}
	if outputDir == "" {
		return s.recorder.AlreadySucceeded(ctx, task.JobID)
	}
	return s.recorder.Begin(ctx, task.JobID, domain.NewJobStatus(*task, domain.JobStateRunning),
		func(next, prev *domain.JobStatus) {
			next.CarryFrom(prev)
			next.OutputDir = outputDir
			next.Attempts++
		})
}

// markSucceeded records success, with the headline of the state the run ended with.
func (s statusRecorder) markSucceeded(ctx context.Context, task *domain.Task, state *kitcomic.MangaState) {
	s.record(ctx, task, domain.JobStateSucceeded, func(next *domain.JobStatus) {
		next.ApplyState(state)
	})
}

// markFailed records failure and its reason. state is what the run had when it stopped (nil
// when it failed before loading or making one); savePartialResults has saved it, so its counts
// are what the work now holds.
func (s statusRecorder) markFailed(ctx context.Context, task *domain.Task, state *kitcomic.MangaState, cause error) {
	if cause == nil {
		return
	}
	s.record(ctx, task, domain.JobStateFailed, func(next *domain.JobStatus) {
		next.ApplyState(state)
		next.Error = cause.Error()
	})
}

// record assembles and saves the status for this record.
//
// The Recorder carries Attempts, QueuedAt and Title over from the previous record; CarryFrom
// carries the ap-story fields. apply runs after both, so this run's values win.
func (s statusRecorder) record(
	ctx context.Context,
	task *domain.Task,
	state domain.JobState,
	apply func(next *domain.JobStatus),
) {
	if task == nil {
		return
	}
	s.recorder.Record(ctx, task.JobID, domain.NewJobStatus(*task, state), func(next, prev *domain.JobStatus) {
		next.CarryFrom(prev)
		if apply != nil {
			apply(next)
		}
	})
}
