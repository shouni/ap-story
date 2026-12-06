package repository

import (
	"context"
	"errors"
	"io"
	"iter"
	"slices"
	"sync"
	"testing"
	"time"

	kitports "github.com/shouni/go-comic-kit/ports"
	"github.com/shouni/go-remote-io/remoteio"
	"github.com/shouni/go-remote-io/remoteio/memio"

	"github.com/shouni/ap-story/internal/config"
	"github.com/shouni/ap-story/internal/domain"
)

// memStore is a storage fake wrapping memio.
//
// Storage behaviour such as folding listings, how absence is returned and the unit of deletion belongs
// to memio (which passes the same conformance suite as the real handlers). All that is left here is the
// record of calls: "what was opened" and "what was scanned".
//
// This fake used to implement Delete as a prefix delete. The real Delete
// removes a single object, so things that would not be deleted in production
// were deleted in tests.
type memStore struct {
	remoteio.Store
	h *memio.Handler

	mu      sync.Mutex
	deleted []string
	// opens records the paths opened (for assertions on the read count).
	opens []string
	// lists records the prefixes listed (for assertions on the scan count).
	lists []string
}

func newMemStore() *memStore {
	m := &memStore{h: memio.New(memio.WithScheme(remoteio.SchemeGCS))}
	m.Store = remoteio.NewStore(m.h)
	return m
}

func (m *memStore) Open(ctx context.Context, name string) (io.ReadCloser, error) {
	m.mu.Lock()
	m.opens = append(m.opens, name)
	m.mu.Unlock()
	return m.Store.Open(ctx, name)
}

func (m *memStore) List(ctx context.Context, name string, opts ...remoteio.ListOption) iter.Seq2[remoteio.Entry, error] {
	m.mu.Lock()
	m.lists = append(m.lists, name)
	m.mu.Unlock()
	return m.Store.List(ctx, name, opts...)
}

func (m *memStore) Delete(ctx context.Context, name string) error {
	m.mu.Lock()
	m.deleted = append(m.deleted, name)
	m.mu.Unlock()
	return m.Store.Delete(ctx, name)
}

// Sub delegates to the library's Sub. Using the Sub promoted from the embedding as is would make the
// scope's base the embedded Store, and the recording above would be bypassed.
func (m *memStore) Sub(prefix string) remoteio.Store { return remoteio.Sub(m, prefix) }

// put places a precondition object.
func (m *memStore) put(uri, body string) {
	if err := m.h.Seed(uri, []byte(body)); err != nil {
		panic(err)
	}
}

// get returns the stored content.
func (m *memStore) get(t *testing.T, uri string) []byte {
	t.Helper()
	data, err := remoteio.ReadAll(context.Background(), m.Store, uri)
	if err != nil {
		t.Fatalf("read(%s) error = %v", uri, err)
	}
	return data
}

// has reports whether the target is stored.
func (m *memStore) has(uri string) bool {
	ok, err := m.Exists(context.Background(), uri)
	return err == nil && ok
}

func newTestRepository(store *memStore) *ComicRepository {
	return newTestRepositoryWithStatus(store, newFakeStatusStore())
}

func newTestRepositoryWithStatus(store *memStore, status *fakeStatusStore) *ComicRepository {
	repo, err := NewComicRepository(config.StorageConfig{GCSBucket: "test-bucket"}, store, status)
	if err != nil {
		panic(err)
	}
	return repo
}

func putState(store *memStore, jobID, body string) {
	store.put("gs://test-bucket/comics/"+jobID+"/comic_state.json", body)
}

func TestListHistoryPageBuildsRowsFromStatusAlone(t *testing.T) {
	t.Parallel()

	queuedAt := time.Date(2026, 12, 6, 3, 0, 0, 0, time.UTC)
	status := newFakeStatusStore(succeededComic("c-20261206-030000-000000000001", "夜明けのデプロイ", queuedAt))
	store := newMemStore()
	repo := newTestRepositoryWithStatus(store, status)

	page, err := repo.ListHistoryPage(context.Background(), "", 2, 20)
	if err != nil {
		t.Fatalf("ListHistoryPage failed: %v", err)
	}
	if page.Total != 1 || len(page.Items) != 1 {
		t.Fatalf("page = %+v, want 1 item", page)
	}
	want := domain.ComicHistory{
		JobID:        "c-20261206-030000-000000000001",
		Kind:         domain.JobKindComic,
		Title:        "夜明けのデプロイ",
		StyleMode:    "cel_graphic",
		ChapterCount: 2,
		PanelCount:   12,
		PageCount:    3,
		State:        domain.JobStateSucceeded,
		CreatedAt:    "2026-12-06T03:00:00Z",
		UpdatedAt:    "2026-12-06T03:30:00Z",
	}
	if page.Items[0] != want {
		t.Errorf("row = %+v, want %+v", page.Items[0], want)
	}
	// The page number and size go to the query, and the works filter is applied.
	if status.lastPage != 2 || status.lastPerPage != 20 || status.lastOptions != 1 {
		t.Errorf("List(page=%d, perPage=%d, %d options), want (2, 20, 1)", status.lastPage, status.lastPerPage, status.lastOptions)
	}
	// A row costs no read of comic_state.json and no bucket scan.
	if len(store.opens) != 0 || len(store.lists) != 0 {
		t.Errorf("opened %v and listed %v, want no GCS access", store.opens, store.lists)
	}
}

// A work with no title yet (queued, or failed before its outline) is listed under its job ID,
// with its state, so it can be opened and deleted.
func TestListHistoryPageKeepsUntitledJobs(t *testing.T) {
	t.Parallel()

	var failed domain.JobStatus
	failed.JobID = "c-20261206-040000-000000000002"
	failed.State = domain.JobStateFailed
	failed.Kind = domain.JobKindComic
	repo := newTestRepositoryWithStatus(newMemStore(), newFakeStatusStore(failed))

	page, err := repo.ListHistoryPage(context.Background(), "", 1, 20)
	if err != nil {
		t.Fatalf("ListHistoryPage failed: %v", err)
	}
	if len(page.Items) != 1 {
		t.Fatalf("items = %+v, want 1", page.Items)
	}
	row := page.Items[0]
	if row.Title != failed.JobID || !row.Failed() || row.InFlight() {
		t.Errorf("row = %+v, want the job ID as title and the failed state", row)
	}
}

func TestListHistoryPageReportsQueryFailure(t *testing.T) {
	t.Parallel()

	status := newFakeStatusStore()
	status.listErr = errors.New("firestore down")
	repo := newTestRepositoryWithStatus(newMemStore(), status)

	if _, err := repo.ListHistoryPage(context.Background(), "", 1, 20); err == nil {
		t.Fatal("ListHistoryPage() error = nil, want the query failure")
	}
}

// The home page shows an excerpt, so it takes the latest rows without a count.
func TestLatestHistoryRunsNoCount(t *testing.T) {
	t.Parallel()

	status := newFakeStatusStore(succeededComic("c-20261206-030000-000000000001", "作品", time.Now()))
	repo := newTestRepositoryWithStatus(newMemStore(), status)

	items, err := repo.LatestHistory(context.Background(), 5)
	if err != nil {
		t.Fatalf("LatestHistory failed: %v", err)
	}
	if len(items) != 1 || items[0].Title != "作品" {
		t.Errorf("items = %+v", items)
	}
	if status.latestCalls != 1 || status.listCalls != 0 || status.lastLimit != 5 || status.lastOptions != 1 {
		t.Errorf("latest=%d list=%d limit=%d options=%d, want 1/0/5/1",
			status.latestCalls, status.listCalls, status.lastLimit, status.lastOptions)
	}
}

func TestGetStateRoundTrip(t *testing.T) {
	t.Parallel()

	store := newMemStore()
	putState(store, "job-1", `{"version":1,"id":"job-1","title":"夜明けのデプロイ","panels":[]}`)
	repo := newTestRepository(store)

	state, err := repo.GetState(context.Background(), "job-1")
	if err != nil {
		t.Fatalf("GetState failed: %v", err)
	}
	if state.Title != "夜明けのデプロイ" {
		t.Errorf("Title = %q, want %q", state.Title, "夜明けのデプロイ")
	}
}

func TestGetStateRejectsInvalidJobID(t *testing.T) {
	t.Parallel()

	repo := newTestRepository(newMemStore())
	if _, err := repo.GetState(context.Background(), "../escape"); err == nil {
		t.Error("GetState with invalid job id succeeded, want error")
	}
}

func TestGetStateNotFound(t *testing.T) {
	t.Parallel()

	repo := newTestRepository(newMemStore())
	if _, err := repo.GetState(context.Background(), "missing-job"); err == nil {
		t.Error("GetState for missing job succeeded, want error")
	}
}

func TestDeleteHistoryRemovesStateAndStatus(t *testing.T) {
	t.Parallel()

	const jobID = "c-20261206-030000-000000000001"
	store := newMemStore()
	putState(store, jobID, `{"version":1,"id":"job-1","title":"t","panels":[]}`)
	status := newFakeStatusStore(succeededComic(jobID, "t", time.Now()))
	repo := newTestRepositoryWithStatus(store, status)

	if err := repo.DeleteHistory(context.Background(), jobID); err != nil {
		t.Fatalf("DeleteHistory failed: %v", err)
	}
	if store.has("gs://test-bucket/comics/" + jobID + "/comic_state.json") {
		t.Error("state file was not deleted")
	}
	// The status lives in Firestore, outside the prefix. Left behind, the work stays listed.
	if !slices.Contains(status.deleted, jobID) {
		t.Errorf("status deletes = %v, want %s", status.deleted, jobID)
	}
}

// A job that failed before its outline has nothing in GCS; its status is all there is, so a
// failure to delete it is the call's failure rather than a warning.
func TestDeleteHistoryOfAStatusOnlyJob(t *testing.T) {
	t.Parallel()

	const jobID = "c-20261206-030000-000000000001"

	t.Run("deleted", func(t *testing.T) {
		t.Parallel()
		status := newFakeStatusStore()
		if err := newTestRepositoryWithStatus(newMemStore(), status).DeleteHistory(context.Background(), jobID); err != nil {
			t.Fatalf("DeleteHistory failed: %v", err)
		}
		if !slices.Contains(status.deleted, jobID) {
			t.Errorf("status deletes = %v, want %s", status.deleted, jobID)
		}
	})

	t.Run("status delete fails", func(t *testing.T) {
		t.Parallel()
		status := newFakeStatusStore()
		status.deleteErr = errors.New("firestore down")
		if err := newTestRepositoryWithStatus(newMemStore(), status).DeleteHistory(context.Background(), jobID); err == nil {
			t.Fatal("DeleteHistory() error = nil, want the status delete failure")
		}
	})

	t.Run("artifacts deleted, status delete fails", func(t *testing.T) {
		t.Parallel()
		store := newMemStore()
		putState(store, jobID, `{"version":1,"title":"t"}`)
		status := newFakeStatusStore()
		status.deleteErr = errors.New("firestore down")
		if err := newTestRepositoryWithStatus(store, status).DeleteHistory(context.Background(), jobID); err != nil {
			t.Fatalf("DeleteHistory() error = %v, want success with a warning", err)
		}
	})
}

// It tells apart a state that does not exist yet from one that exists but cannot be read.
//
// Both used to be collapsed into "not found" with the causing error discarded, so a
// permission error and a GCS outage alike showed on screen as 「作品がありません」, with no
// reason in the logs. The two call for opposite decisions (go ahead / wait).
func TestGetStateSeparatesMissingFromUnreadable(t *testing.T) {
	t.Parallel()

	const jobID = "c20260718-000000-aaaa1111"

	t.Run("state does not exist yet", func(t *testing.T) {
		t.Parallel()

		_, err := newTestRepository(newMemStore()).GetState(context.Background(), jobID)
		if !errors.Is(err, domain.ErrStateNotFound) {
			t.Fatalf("GetState() error = %v, want ErrStateNotFound", err)
		}
		if errors.Is(err, domain.ErrStateUnavailable) {
			t.Error("an unrecorded state also matches \"unreadable\"")
		}
	})

	t.Run("exists but unreadable", func(t *testing.T) {
		t.Parallel()

		store := newMemStore()
		// Broken JSON is on the "exists but cannot be read" side. Treating it like a missing state would
		// treat the corruption as a finished generation without anyone noticing.
		store.put("gs://test-bucket/comics/"+jobID+"/comic_state.json", "{ broken")

		_, err := newTestRepository(store).GetState(context.Background(), jobID)
		if !errors.Is(err, domain.ErrStateUnavailable) {
			t.Fatalf("GetState() error = %v, want ErrStateUnavailable", err)
		}
		if errors.Is(err, domain.ErrStateNotFound) {
			t.Error("a merely unreadable state also matches \"missing\"")
		}
		// Keep the cause. Discarding it leaves no trace of why it cannot be read.
		// Check the sentinel go-comic-kit's store.Load wraps a parse failure in, not its wording.
		if !errors.Is(err, kitports.ErrInvalidRequest) {
			t.Errorf("the cause was lost: %v", err)
		}
	})
}
