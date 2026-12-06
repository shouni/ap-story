package repository

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/shouni/go-remote-io/remoteio"

	"github.com/shouni/ap-story/internal/domain"
)

// DeleteHistory deletes the job's full set of artifacts (state, images) from GCS and its status
// document from Firestore.
//
// The status used to sit under comics/{jobID}/ and went with the prefix delete. In Firestore it
// does not, and a document left behind keeps the work in the listing with nothing to open.
//
// When artifacts were deleted, a failed status delete is logged and the call still succeeds:
// what was asked for is gone, and the leftover row can be deleted again. When there were no
// artifacts (a job that failed before its outline), the document is all there is, so failing to
// delete it is the call's failure.
func (r *ComicRepository) DeleteHistory(ctx context.Context, jobID string) error {
	outputDir, err := r.jobOutputDir(jobID)
	if err != nil {
		return err
	}
	deleted, err := remoteio.DeletePrefix(ctx, r.store, outputDir)
	if err != nil {
		return fmt.Errorf("failed to delete comic %q: %w", jobID, err)
	}
	if err := r.deleteStatus(ctx, jobID); err != nil {
		if deleted == 0 {
			return err
		}
		slog.WarnContext(ctx, "deleted the artifacts but not the job status; the work stays listed",
			"job_id", jobID, "error", err)
	}
	return nil
}

// deleteStatus removes the job's status document. A missing one is not an error.
func (r *ComicRepository) deleteStatus(ctx context.Context, jobID string) error {
	if err := r.status.Delete(ctx, jobID); err != nil && !errors.Is(err, domain.ErrJobStatusNotFound) {
		return fmt.Errorf("failed to delete the job status of %q: %w", jobID, err)
	}
	return nil
}
