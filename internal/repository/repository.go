// Package repository serves the works listing from the job status documents in Firestore, and
// detail reads, edits and deletion from the comic_state.json files on GCS.
package repository

import (
	"context"
	"fmt"
	"time"

	"github.com/shouni/gcp-kit/jobstatus"
	"github.com/shouni/go-comic-kit/asset"
	"github.com/shouni/go-remote-io/remoteio"

	"github.com/shouni/ap-story/internal/config"
	"github.com/shouni/ap-story/internal/domain"
)

// statusStore is what ComicRepository does with job status documents.
// *jobstatus.Store[domain.JobStatus] satisfies it as is; tests pass a fake, since the filters
// are opaque ListOptions that only Firestore (or its emulator) can evaluate.
type statusStore interface {
	Get(ctx context.Context, jobID string) (domain.JobStatus, error)
	Delete(ctx context.Context, jobID string) error
	List(ctx context.Context, page, perPage int, opts ...jobstatus.ListOption) ([]domain.JobStatus, jobstatus.PageMeta, error)
	Latest(ctx context.Context, limit int, opts ...jobstatus.ListOption) ([]domain.JobStatus, error)
}

// ComicRepository lists works from Firestore and reads and writes comic_state.json on GCS.
type ComicRepository struct {
	bucket string
	// store is the root store that takes full URIs. The artifact directories are assembled by
	// domain and also passed to go-comic-kit, so the scope is not narrowed here.
	store remoteio.Store
	// status holds one document per job. It lives apart from the artifacts, so a prefix delete
	// does not remove it; DeleteHistory does that explicitly.
	status statusStore
}

var _ domain.ComicRepository = (*ComicRepository)(nil)

// NewComicRepository builds a ComicRepository. status is the store NewJobStatusStore returns.
func NewComicRepository(storage config.StorageConfig, store remoteio.Store, status statusStore) (*ComicRepository, error) {
	if store == nil {
		return nil, fmt.Errorf("no storage was given")
	}
	if storage.GCSBucket == "" {
		return nil, fmt.Errorf("no bucket was given")
	}
	if status == nil {
		return nil, fmt.Errorf("no job status store was given")
	}
	return &ComicRepository{
		bucket: storage.GCSBucket,
		store:  store,
		status: status,
	}, nil
}

// jobOutputDir returns the GCS URI holding the given job's artifacts.
func (r *ComicRepository) jobOutputDir(jobID string) (string, error) {
	return domain.JobOutputDir(r.bucket, jobID)
}

// stateObjectPath returns the GCS URI of the given job's comic_state.json.
func (r *ComicRepository) stateObjectPath(jobID string) (string, error) {
	outputDir, err := r.jobOutputDir(jobID)
	if err != nil {
		return "", err
	}
	return asset.StateLocation(outputDir), nil
}

func formatTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}
