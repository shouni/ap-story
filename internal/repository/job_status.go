package repository

import (
	"cloud.google.com/go/firestore"
	"github.com/shouni/gcp-kit/jobstatus"

	"github.com/shouni/ap-story/internal/domain"
)

// StatusCollection is the Firestore collection that holds ap-story's job status documents.
//
// The database (FIRESTORE_DATABASE, job-status) is shared by the fleet and each service has its
// own collection, never one shared collection with a discriminator field: a forgotten filter
// would not fail, it would mix another service's jobs into this history. It is a constant
// rather than a setting because it is the service's identity, not a per-deployment value.
// Exported for cmd/backfill-status, which writes the same documents.
const StatusCollection = "ap-story"

// NewJobStatusStore returns the Firestore store of job status documents.
//
// The builder makes exactly one and hands it to the worker's Recorder, the web side's queued
// record and NewComicRepository. Pass it to jobstatus.Recorder unwrapped: the Recorder finds
// Modify by type and runs the redelivery guard in one transaction, and a wrapping type would
// hide it while compilation and tests still pass.
//
// The storage format, job ID normalisation and error classification (ErrNotFound vs
// ErrUnavailable) are gcp-kit's. The document always holds only the latest generation.
func NewJobStatusStore(client *firestore.Client) *jobstatus.Store[domain.JobStatus] {
	return jobstatus.NewStore[domain.JobStatus](client, StatusCollection)
}

var (
	_ domain.JobStatusStore                = (*jobstatus.Store[domain.JobStatus])(nil)
	_ statusStore                          = (*jobstatus.Store[domain.JobStatus])(nil)
	_ jobstatus.Modifier[domain.JobStatus] = (*jobstatus.Store[domain.JobStatus])(nil)
)
