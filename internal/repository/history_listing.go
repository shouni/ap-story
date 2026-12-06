package repository

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/shouni/gcp-kit/jobstatus"
	kitcomic "github.com/shouni/go-comic-kit/comic"
	kitports "github.com/shouni/go-comic-kit/ports"
	"github.com/shouni/go-comic-kit/store"

	"github.com/shouni/ap-story/internal/domain"
)

// kindListing is a listing's filter: kind == the given kind (comic when empty), ordered by
// queued_at descending (jobstatus' default). The pair needs a composite index (kind ASC,
// queued_at DESC) on the ap-story collection, kept in the infrastructure repository; one index
// serves every kind, since only the equality value differs. The Firestore emulator does not
// enforce indexes, so a missing one fails only once deployed.
//
// The filter is on the kind, not on the command: the status document records the latest
// command, and a work also receives generate_design_sheet through /regenerate (see domain.kindOf).
func kindListing(kind domain.JobKind) jobstatus.ListOption {
	if kind == "" {
		kind = domain.JobKindComic
	}
	return jobstatus.WithField("kind", string(kind))
}

// ListHistoryPage fetches one page of jobs of the given kind (works when empty), newest first.
//
// It is one Firestore query for the page plus one count aggregation for the total, and reads
// no comic_state.json: everything a row shows is on the status document (domain.JobStatus).
// It used to list comics/ and design-jobs/ on GCS, sort the IDs, and open each state on the
// page, behind two TTL caches because the scan grew with every job.
//
// Works that are queued, running or failed are listed too, with their state. A row with no
// title yet shows its job ID.
func (r *ComicRepository) ListHistoryPage(ctx context.Context, kind domain.JobKind, page int, perPage int) (domain.ComicHistoryPage, error) {
	statuses, meta, err := r.status.List(ctx, page, perPage, kindListing(kind))
	if err != nil {
		return domain.ComicHistoryPage{}, fmt.Errorf("failed to list the works: %w", err)
	}
	return domain.ComicHistoryPage{Items: historiesFromStatuses(statuses), PageMeta: meta}, nil
}

// LatestHistory returns the newest limit works. It runs no count, which the home page's
// excerpt has no use for.
func (r *ComicRepository) LatestHistory(ctx context.Context, limit int) ([]domain.ComicHistory, error) {
	statuses, err := r.status.Latest(ctx, limit, kindListing(domain.JobKindComic))
	if err != nil {
		return nil, fmt.Errorf("failed to list the latest works: %w", err)
	}
	return historiesFromStatuses(statuses), nil
}

func historiesFromStatuses(statuses []domain.JobStatus) []domain.ComicHistory {
	items := make([]domain.ComicHistory, 0, len(statuses))
	for _, status := range statuses {
		items = append(items, historyFromStatus(status))
	}
	return items
}

// historyFromStatus maps a status document onto a listing row.
func historyFromStatus(status domain.JobStatus) domain.ComicHistory {
	title := strings.TrimSpace(status.Title)
	if title == "" {
		title = status.JobID
	}
	return domain.ComicHistory{
		JobID:        status.JobID,
		Kind:         status.Kind,
		Title:        title,
		StyleMode:    status.StyleMode,
		ChapterCount: status.ChapterCount,
		PanelCount:   status.PanelCount,
		PageCount:    status.PageCount,
		State:        status.State,
		CreatedAt:    formatTime(status.QueuedAt),
		UpdatedAt:    formatTime(status.UpdatedAt),
	}
}

// GetState fetches the MangaState of the given job.
//
// It returns domain.ErrStateNotFound when there is no state yet, and domain.ErrStateUnavailable when
// one should exist but could not be read. The split uses go-comic-kit's sentinel returned by store.Load
// (ports.ErrNotFound), so it adds no round trip to storage.
//
// Both wrap the causing error. Everything used to be collapsed into "not found" with the cause
// discarded, so a permission error and a GCS outage alike showed on screen as 「作品がありません」,
// with no reason in the logs.
func (r *ComicRepository) GetState(ctx context.Context, jobID string) (*kitcomic.MangaState, error) {
	if err := domain.ValidateJobID(jobID); err != nil {
		return nil, err
	}
	statePath, err := r.stateObjectPath(jobID)
	if err != nil {
		return nil, err
	}
	state, err := store.Load(ctx, r.store, statePath)
	if err != nil {
		// Since go-comic-kit v1.6.0, store.Load classifies failures with the ports sentinels.
		// "Not there yet" is ports.ErrNotFound, and the underlying os.ErrNotExist is not wrapped.
		// A broken state (ports.ErrInvalidRequest) goes to the "exists but unreadable" side.
		if errors.Is(err, kitports.ErrNotFound) || errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("%w (job %q): %w", domain.ErrStateNotFound, jobID, err)
		}
		return nil, fmt.Errorf("%w (job %q): %w", domain.ErrStateUnavailable, jobID, err)
	}
	return state, nil
}
