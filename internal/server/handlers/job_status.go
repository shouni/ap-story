package handlers

import (
	"context"
	"net/http"
	"time"

	"github.com/shouni/gcp-kit/jobstatus"

	"github.com/shouni/ap-story/internal/domain"
)

// recordFailureTimeout bounds the write that turns queued into failed.
const recordFailureTimeout = 5 * time.Second

// enqueue records queued and hands the task to the queue. When the queue refuses it, the record
// becomes failed: no worker will ever pick the job up, so left as queued it would look in progress
// forever.
func (h *Handler) enqueue(r *http.Request, task domain.Task) error {
	h.recordQueuedStatus(r, task)
	err := h.taskQueue.Enqueue(r.Context(), task)
	if err != nil {
		// Detached: a caller that went away may be the very reason the enqueue failed.
		ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), recordFailureTimeout)
		defer cancel()
		h.recordStatus(ctx, task, domain.JobStateFailed, err.Error())
	}
	return err
}

// recordQueuedStatus records queued as the job status.
//
// It comes before the enqueue. The worker reads the status before the task it received and,
// if it is succeeded, skips it as "a completed job delivered again". Cloud Tasks delivers within
// tens of milliseconds, so writing after enqueueing would let the next operation on the same work read the
// previous succeeded and be silently dropped (the job status is per job_id, not per command).
//
// The record goes through jobstatus.Recorder, not a bare Save, because the document is also the
// works listing's row: a bare Save would blank the title, the counts and the kind of a work every
// time a render or a regeneration was queued on it, and reset queued_at, which orders the listing.
// The Recorder carries the common fields (QueuedAt, Title) and CarryFrom carries the headline.
// Attempts is the exception: it counts the tries of the command just queued, so it starts again.
//
// A failure to record still counts as accepted (the Recorder logs it). A failure here is a
// Firestore problem and no reason to stop the task; the status just cannot be followed.
func (h *Handler) recordQueuedStatus(r *http.Request, task domain.Task) {
	h.recordStatus(r.Context(), task, domain.JobStateQueued, "")
}

func (h *Handler) recordStatus(ctx context.Context, task domain.Task, state domain.JobState, reason string) {
	if h.jobStatus == nil {
		return
	}
	recorder := jobstatus.NewRecorder[domain.JobStatus](h.jobStatus)
	recorder.Record(ctx, task.JobID, domain.NewJobStatus(task, state),
		func(next, prev *domain.JobStatus) {
			next.CarryFrom(prev)
			next.Attempts = 0
			next.Error = reason
		})
}
