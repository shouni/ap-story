package main

import (
	"bytes"
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/shouni/go-comic-kit/comic"
	"github.com/shouni/go-remote-io/remoteio"
	"github.com/shouni/go-remote-io/remoteio/memio"

	"github.com/shouni/ap-story/internal/domain"
)

type fakeDocs struct {
	mu      sync.Mutex
	docs    map[string]domain.JobStatus
	creates int
}

func (f *fakeDocs) Exists(_ context.Context, jobID string) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	_, ok := f.docs[jobID]
	return ok, nil
}

func (f *fakeDocs) Create(_ context.Context, jobID string, status domain.JobStatus) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.docs[jobID]; ok {
		return errAlreadyExists
	}
	f.docs[jobID] = status
	f.creates++
	return nil
}

const (
	workID     = "c-20261201-090000-000000000001"
	legacyID   = "c20260718-113045-1a2b3c4d"
	sheetID    = "c-20261202-090000-000000000002"
	failedID   = "c-20261203-090000-000000000003"
	existingID = "c-20261204-090000-000000000004"
)

func seedBucket(t *testing.T) remoteio.Store {
	t.Helper()
	h := memio.New(memio.WithScheme(remoteio.SchemeGCS))
	seed := func(uri, body string) {
		if err := h.Seed(uri, []byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	// A rendered work. status.json's queued_at is the last render, a week after the job was made.
	seed("gs://b/comics/"+workID+"/status.json",
		`{"job_id":"`+workID+`","command":"render_comic","state":"succeeded","title":"夜明け","attempts":1,`+
			`"queued_at":"2026-12-08T00:00:00Z","updated_at":"2026-12-08T00:10:00Z","output_dir":"gs://b/comics/`+workID+`"}`)
	seed("gs://b/comics/"+workID+"/comic_state.json",
		`{"version":1,"id":"`+workID+`","title":"夜明け","style_mode":"cel_graphic",`+
			`"chapters":[{"id":"ch01"},{"id":"ch02"}],"panels":[{"id":"p1"},{"id":"p2"},{"id":"p3"}],"pages":[{"page_number":1}]}`)
	seed("gs://b/comics/"+workID+"/images/panel_p1.png", "png")
	// A work made before status recording: a state and nothing else, legacy ID format.
	seed("gs://b/comics/"+legacyID+"/comic_state.json",
		`{"version":1,"id":"`+legacyID+`","title":"古い作品","chapters":[{"id":"ch01"}]}`)
	// A standalone design sheet: its status sits under comics/, its state under design-jobs/.
	seed("gs://b/comics/"+sheetID+"/status.json", `{"job_id":"`+sheetID+`","command":"generate_design_sheet","state":"succeeded"}`)
	seed("gs://b/design-jobs/"+sheetID+"/comic_state.json", `{"version":1,"id":"`+sheetID+`"}`)
	// A work that failed before its outline: status.json alone.
	seed("gs://b/comics/"+failedID+"/status.json",
		`{"job_id":"`+failedID+`","command":"compose_comic","state":"failed","error":"boom"}`)
	// Already in Firestore.
	seed("gs://b/comics/"+existingID+"/status.json", `{"job_id":"`+existingID+`","state":"succeeded"}`)
	return remoteio.NewStore(h)
}

func TestBackfillDryRunWritesNothing(t *testing.T) {
	t.Parallel()

	docs := &fakeDocs{docs: map[string]domain.JobStatus{existingID: {}}}
	var out bytes.Buffer
	sum, err := backfill{store: seedBucket(t), docs: docs, bucket: "b", out: &out}.run(context.Background())
	if err != nil {
		t.Fatalf("run() error = %v", err)
	}
	if docs.creates != 0 {
		t.Errorf("a dry run created %d documents", docs.creates)
	}
	if sum != (summary{Jobs: 5, Create: 4, Exists: 1}) {
		t.Errorf("summary = %+v\n%s", sum, out.String())
	}
	// Newest first, one line per job.
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 5 || !strings.HasPrefix(lines[0], "exists\t"+existingID) || !strings.Contains(lines[4], legacyID) {
		t.Errorf("output =\n%s", out.String())
	}
}

func TestBackfillApplyBuildsWhatTheServiceWould(t *testing.T) {
	t.Parallel()

	docs := &fakeDocs{docs: map[string]domain.JobStatus{}}
	var out bytes.Buffer
	b := backfill{store: seedBucket(t), docs: docs, bucket: "b", apply: true, out: &out}
	if _, err := b.run(context.Background()); err != nil {
		t.Fatalf("run() error = %v", err)
	}

	work := docs.docs[workID]
	if work.Kind != domain.JobKindComic || work.State != domain.JobStateSucceeded || work.Title != "夜明け" ||
		work.StyleMode != "cel_graphic" || work.ChapterCount != 2 || work.PanelCount != 3 || work.PageCount != 1 ||
		work.Attempts != 1 || work.Command != "render_comic" {
		t.Errorf("work = %+v", work)
	}
	// queued_at orders the listing: the job's creation, not its last render.
	if want := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC); !work.QueuedAt.Equal(want) {
		t.Errorf("work queued_at = %s, want %s", work.QueuedAt, want)
	}
	if want := time.Date(2026, 12, 8, 0, 10, 0, 0, time.UTC); !work.UpdatedAt.Equal(want) {
		t.Errorf("work updated_at = %s, want %s (kept, not stamped now)", work.UpdatedAt, want)
	}

	legacy := docs.docs[legacyID]
	if legacy.Kind != domain.JobKindComic || legacy.State != domain.JobStateSucceeded ||
		legacy.Command != string(domain.TaskCommandComposeComic) || legacy.Title != "古い作品" ||
		legacy.OutputDir != "gs://b/comics/"+legacyID || legacy.QueuedAt.IsZero() {
		t.Errorf("legacy = %+v", legacy)
	}
	if sheet := docs.docs[sheetID]; sheet.Kind != domain.JobKindDesignSheet {
		t.Errorf("design sheet kind = %q, want design_sheet", sheet.Kind)
	}
	if failed := docs.docs[failedID]; failed.Kind != domain.JobKindComic || failed.State != domain.JobStateFailed || failed.Error != "boom" {
		t.Errorf("failed = %+v", failed)
	}

	// Idempotent: a second run finds every document and creates none.
	before := docs.creates
	sum, err := b.run(context.Background())
	if err != nil {
		t.Fatalf("second run() error = %v", err)
	}
	if docs.creates != before || sum.Exists != 5 {
		t.Errorf("second run created %d, summary %+v", docs.creates-before, sum)
	}
}

// A chapterless state left under comics/ is where standalone sheets used to be saved.
func TestKindOfALegacyDesignOnlyState(t *testing.T) {
	t.Parallel()

	status, ok := buildStatus("c20260718-000000-eeee5555", "b", sources{comicState: newState(0)}, time.Now())
	if !ok || status.Kind != domain.JobKindDesignSheet || status.Command != string(domain.TaskCommandGenerateDesignSheet) {
		t.Errorf("status = %+v, %t", status, ok)
	}
	if _, ok := buildStatus("c20260718-000000-eeee5555", "b", sources{}, time.Now()); ok {
		t.Error("built a document from nothing")
	}
}

func newState(chapters int) *comic.MangaState {
	s := &comic.MangaState{Version: comic.StateSchemaVersion}
	for range chapters {
		s.Chapters = append(s.Chapters, comic.Chapter{})
	}
	return s
}
