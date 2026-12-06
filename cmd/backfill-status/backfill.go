package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/shouni/go-comic-kit/asset"
	"github.com/shouni/go-comic-kit/comic"
	"github.com/shouni/go-comic-kit/store"
	"github.com/shouni/go-remote-io/remoteio"
	"github.com/shouni/go-utils/jobid"

	"github.com/shouni/ap-story/internal/domain"
)

// statusDocs is the Firestore side of the backfill: whether a job's document exists, and
// creating one that must not exist yet.
type statusDocs interface {
	Exists(ctx context.Context, jobID string) (bool, error)
	// Create writes the document only when it is missing, and returns errAlreadyExists when
	// another writer (the service itself) got there first.
	Create(ctx context.Context, jobID string, status domain.JobStatus) error
}

// errAlreadyExists reports that Create found a document already there.
var errAlreadyExists = errors.New("status document already exists")

// backfill holds one run's inputs.
type backfill struct {
	store  remoteio.Store
	docs   statusDocs
	bucket string
	apply  bool
	out    io.Writer
	// only limits the run to these job IDs (empty means every job found in the bucket).
	only []string
}

// summary counts what a run did.
type summary struct {
	Jobs, Create, Exists, Skip, Errors int
}

// run lists the jobs in the bucket and creates the status document of each one that has none.
//
// It is idempotent: an existing document is never read into or overwritten, so running it again
// (or after the service has started writing documents) creates only what is still missing.
func (b backfill) run(ctx context.Context) (summary, error) {
	jobIDs := b.only
	if len(jobIDs) == 0 {
		var err error
		if jobIDs, err = b.listJobs(ctx); err != nil {
			return summary{}, err
		}
	}

	var sum summary
	for _, jobID := range jobIDs {
		sum.Jobs++
		action, detail, err := b.one(ctx, jobID)
		switch {
		case err != nil:
			sum.Errors++
			b.printf("error\t%s\t%v\n", jobID, err)
			continue
		case action == "exists":
			sum.Exists++
		case action == "skip":
			sum.Skip++
		default:
			sum.Create++
		}
		if detail == "" {
			b.printf("%s\t%s\n", action, jobID)
		} else {
			b.printf("%s\t%s\t%s\n", action, jobID, detail)
		}
	}
	return sum, nil
}

// printf writes one report line. A failed write to stdout has nowhere better to go.
func (b backfill) printf(format string, args ...any) {
	_, _ = fmt.Fprintf(b.out, format, args...)
}

// one handles one job. action is "exists", "skip", "create" (dry run) or "created".
func (b backfill) one(ctx context.Context, jobID string) (action, detail string, err error) {
	if err := domain.ValidateJobID(jobID); err != nil {
		return "skip", "invalid job ID", nil
	}
	exists, err := b.docs.Exists(ctx, jobID)
	if err != nil {
		return "", "", fmt.Errorf("check the status document: %w", err)
	}
	if exists {
		return "exists", "", nil
	}

	src, err := b.load(ctx, jobID)
	if err != nil {
		return "", "", err
	}
	status, ok := buildStatus(jobID, b.bucket, src, time.Now().UTC())
	if !ok {
		return "skip", "no status.json and no comic_state.json", nil
	}
	detail = describe(status)
	if !b.apply {
		return "create", detail, nil
	}
	if err := b.docs.Create(ctx, jobID, status); err != nil {
		if errors.Is(err, errAlreadyExists) {
			return "exists", "", nil
		}
		return "", "", fmt.Errorf("create the status document: %w", err)
	}
	return "created", detail, nil
}

// sources are a job's objects in GCS that the status document is built from.
type sources struct {
	// legacy is comics/{jobID}/status.json, written by the service before the move to Firestore.
	legacy *domain.JobStatus
	// comicState is comics/{jobID}/comic_state.json.
	comicState *comic.MangaState
	// designState is design-jobs/{jobID}/comic_state.json (a standalone design-sheet job).
	designState *comic.MangaState
}

func (b backfill) load(ctx context.Context, jobID string) (sources, error) {
	var src sources
	comicDir, err := domain.JobOutputDir(b.bucket, jobID)
	if err != nil {
		return src, err
	}
	designDir, err := domain.DesignJobOutputDir(b.bucket, jobID)
	if err != nil {
		return src, err
	}

	if src.legacy, err = readLegacyStatus(ctx, b.store, comicDir+"/status.json"); err != nil {
		return src, err
	}
	if src.comicState, err = loadState(ctx, b.store, comicDir); err != nil {
		return src, err
	}
	if src.designState, err = loadState(ctx, b.store, designDir); err != nil {
		return src, err
	}
	return src, nil
}

// readLegacyStatus reads the old status.json. Its JSON keys are the ones domain.JobStatus
// still uses, so it decodes straight into it. Missing is nil, not an error.
func readLegacyStatus(ctx context.Context, st remoteio.Store, uri string) (*domain.JobStatus, error) {
	body, err := remoteio.ReadAll(ctx, st, uri)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, fmt.Errorf("read %s: %w", uri, err)
	}
	var status domain.JobStatus
	if err := json.Unmarshal(body, &status); err != nil {
		return nil, fmt.Errorf("decode %s: %w", uri, err)
	}
	return &status, nil
}

// loadState reads the comic_state.json in dir. Missing is nil; unreadable is an error, so a
// transient failure never becomes a document built as if the work had no state.
func loadState(ctx context.Context, st remoteio.Store, dir string) (*comic.MangaState, error) {
	statePath, err := asset.StatePath(dir)
	if err != nil {
		return nil, err
	}
	state, err := store.LoadIfExists(ctx, st, statePath)
	if err != nil {
		return nil, fmt.Errorf("load %s: %w", statePath, err)
	}
	return state, nil
}

// buildStatus builds the document the service would hold for this job, from what GCS has.
// ok is false when there is nothing to build from.
//
// The rules follow the service's own:
//   - the kind: a state under design-jobs/, or a chapterless state under comics/ (the legacy
//     place for standalone sheets), is a design-sheet job; a state with chapters is a work; with
//     no state at all the recorded command decides (a work that failed before its outline is
//     listed, so it can be deleted);
//   - the common fields come from status.json; with none, a job whose state can be read is
//     succeeded (handlers.completedStatus reads it the same way);
//   - queued_at is the creation time embedded in the job ID. status.json's own queued_at is the
//     time of the last command queued on the job (the old queued record was a bare overwrite),
//     and ordering the listing by it would move every rendered work to the top. The ID's time is
//     what the GCS listing sorted by;
//   - the headline (title, style, counts) comes from the state, as the worker writes it.
func buildStatus(jobID, bucket string, src sources, now time.Time) (domain.JobStatus, bool) {
	if src.legacy == nil && src.comicState == nil && src.designState == nil {
		return domain.JobStatus{}, false
	}

	var status domain.JobStatus
	if src.legacy != nil {
		status = *src.legacy
	}
	status.JobID = jobID
	status.Kind = kindFor(src)

	state := src.comicState
	if state == nil {
		state = src.designState
	}
	if src.legacy == nil {
		status.State = domain.JobStateSucceeded
		status.Command = string(domain.TaskCommandComposeComic)
		if status.Kind == domain.JobKindDesignSheet {
			status.Command = string(domain.TaskCommandGenerateDesignSheet)
		}
	}
	if status.OutputDir == "" {
		status.OutputDir, _ = domain.JobOutputDir(bucket, jobID)
	}
	status.ApplyState(state)

	status.QueuedAt = firstTime(createdAt(jobID), stateTime(state, true), status.QueuedAt, status.UpdatedAt, now)
	status.UpdatedAt = firstTime(status.UpdatedAt, stateTime(state, false), status.QueuedAt)
	return status, true
}

func kindFor(src sources) domain.JobKind {
	switch {
	case src.comicState != nil && len(src.comicState.Chapters) > 0:
		return domain.JobKindComic
	case src.comicState != nil || src.designState != nil:
		return domain.JobKindDesignSheet
	case src.legacy != nil && src.legacy.Command == string(domain.TaskCommandGenerateDesignSheet):
		return domain.JobKindDesignSheet
	default:
		return domain.JobKindComic
	}
}

func createdAt(jobID string) time.Time {
	t, err := jobid.CreatedAt(jobID)
	if err != nil {
		return time.Time{}
	}
	return t
}

func stateTime(state *comic.MangaState, created bool) time.Time {
	if state == nil {
		return time.Time{}
	}
	if created {
		return state.CreatedAt
	}
	return state.UpdatedAt
}

func firstTime(times ...time.Time) time.Time {
	for _, t := range times {
		if !t.IsZero() {
			return t.UTC()
		}
	}
	return time.Time{}
}

// describe is the dry run's account of a document: enough to check against the works listing.
func describe(s domain.JobStatus) string {
	return fmt.Sprintf("kind=%s\tstate=%s\tcommand=%s\tqueued_at=%s\tchapters=%d panels=%d pages=%d\ttitle=%q",
		s.Kind, s.State, s.Command, s.QueuedAt.Format(time.RFC3339),
		s.ChapterCount, s.PanelCount, s.PageCount, s.Title)
}

// listJobs returns the job IDs under comics/ and design-jobs/, newest first.
func (b backfill) listJobs(ctx context.Context) ([]string, error) {
	seen := map[string]bool{}
	var ids []string
	for _, prefix := range []string{"comics", "design-jobs"} {
		root := remoteio.BuildURI(remoteio.SchemeGCS, b.bucket, prefix) + "/"
		// The delimiter folds each job's objects into one pseudo-directory entry.
		for entry, err := range b.store.List(ctx, root, remoteio.WithDelimiter("/")) {
			if err != nil {
				return nil, fmt.Errorf("list %s: %w", root, err)
			}
			if !entry.IsPrefix {
				continue
			}
			id := path.Base(strings.TrimSuffix(entry.Name, "/"))
			if id == "" || id == "." || seen[id] {
				continue
			}
			seen[id] = true
			ids = append(ids, id)
		}
	}
	slices.SortFunc(ids, func(a, b string) int {
		// Never lexically: legacy and current ID formats sort apart (see domain.NewJobID).
		if c := strings.Compare(jobid.SortKey(b), jobid.SortKey(a)); c != 0 {
			return c
		}
		return strings.Compare(b, a)
	})
	return ids, nil
}
