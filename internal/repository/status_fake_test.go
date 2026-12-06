package repository

import (
	"context"
	"sync"
	"time"

	"github.com/shouni/gcp-kit/jobstatus"
	"github.com/shouni/go-utils/paging"

	"github.com/shouni/ap-story/internal/domain"
)

// fakeStatusStore is the repository's view of the Firestore status store.
//
// It neither filters nor orders: ListOptions are opaque values only Firestore can evaluate, so
// that is covered by the emulator and the infrastructure's index. What is checked here is the
// mapping from a status to a row, what reaches the query, and the deletes.
type fakeStatusStore struct {
	mu sync.Mutex

	statuses []domain.JobStatus
	deleted  []string

	listCalls   int
	latestCalls int
	lastPage    int
	lastPerPage int
	lastLimit   int
	lastOptions int

	listErr   error
	deleteErr error
}

func newFakeStatusStore(statuses ...domain.JobStatus) *fakeStatusStore {
	return &fakeStatusStore{statuses: statuses}
}

func (f *fakeStatusStore) Get(_ context.Context, jobID string) (domain.JobStatus, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, status := range f.statuses {
		if status.JobID == jobID {
			return status, nil
		}
	}
	return domain.JobStatus{}, domain.ErrJobStatusNotFound
}

func (f *fakeStatusStore) Delete(_ context.Context, jobID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.deleteErr != nil {
		return f.deleteErr
	}
	f.deleted = append(f.deleted, jobID)
	return nil
}

func (f *fakeStatusStore) List(_ context.Context, page, perPage int, opts ...jobstatus.ListOption) ([]domain.JobStatus, jobstatus.PageMeta, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.listCalls++
	f.lastPage, f.lastPerPage, f.lastOptions = page, perPage, len(opts)
	if f.listErr != nil {
		return nil, jobstatus.PageMeta{}, f.listErr
	}
	return append([]domain.JobStatus(nil), f.statuses...), paging.New(page, perPage, len(f.statuses)), nil
}

func (f *fakeStatusStore) Latest(_ context.Context, limit int, opts ...jobstatus.ListOption) ([]domain.JobStatus, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.latestCalls++
	f.lastLimit, f.lastOptions = limit, len(opts)
	if f.listErr != nil {
		return nil, f.listErr
	}
	return append([]domain.JobStatus(nil), f.statuses...), nil
}

// succeededComic returns a finished work's status with every headline filled.
func succeededComic(jobID, title string, queuedAt time.Time) domain.JobStatus {
	var status domain.JobStatus
	status.JobID = jobID
	status.Command = string(domain.TaskCommandRenderComic)
	status.State = domain.JobStateSucceeded
	status.Title = title
	status.QueuedAt = queuedAt
	status.UpdatedAt = queuedAt.Add(30 * time.Minute)
	status.Kind = domain.JobKindComic
	status.StyleMode = "cel_graphic"
	status.ChapterCount = 2
	status.PanelCount = 12
	status.PageCount = 3
	return status
}
