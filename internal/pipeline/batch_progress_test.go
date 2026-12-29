package pipeline

import (
	"context"
	"errors"
	"io"
	"testing"

	"github.com/shouni/go-comic-kit/comic"
	"github.com/shouni/go-remote-io/remoteio"

	"github.com/shouni/ap-story/internal/domain"
)

// failingWriter is a Writer whose saves always fail.
type failingWriter struct{ remoteio.Writer }

func (failingWriter) Write(context.Context, string, io.Reader, ...remoteio.WriteOption) error {
	return errors.New("storage is down")
}

// batchContext returns a pipeline context that saves to writer, with a state of two panels.
func batchContext(writer remoteio.Writer) *Context {
	pc := &Context{}
	pc.Task = &domain.Task{JobID: "job-progress"}
	pc.Writer = writer
	pc.OutputDir = "gs://test-bucket/comics/job-progress"
	pc.Manga = &comic.MangaState{
		Version: comic.StateSchemaVersion,
		Panels:  []comic.Panel{{ID: "ch01-p01", Page: 1}, {ID: "ch01-p02", Page: 1}},
	}
	return pc
}

// What a batch has recorded so far is in storage before the batch ends, so a process that
// dies in the middle leaves it there for the redelivered task.
func TestSaveProgressStoresWhatIsRecordedSoFar(t *testing.T) {
	t.Parallel()
	mem := newMemStore()
	pc := batchContext(mem)

	pc.Manga.Panels[0].Generation = &comic.GenerationRecord{ImageURL: "gs://out/ch01-p01.png"}
	// Through the options both batch steps hand to the kit, so a lost wiring fails here too.
	pc.batchOptions("1K", true).OnRecorded(context.Background(), pc.Manga)

	load := &Context{}
	load.Reader = mem
	load.OutputDir = pc.OutputDir
	if err := (LoadStateStep{}).Execute(context.Background(), load); err != nil {
		t.Fatalf("LoadStateStep error = %v", err)
	}
	if load.Manga.Panels[0].Generation == nil || load.Manga.Panels[1].Generation != nil {
		t.Errorf("saved panels = %+v, want only the first recorded", load.Manga.Panels)
	}
}

// A failed save must not stop the batch, and nothing is written once the run is cut off.
func TestSaveProgressDoesNotStopTheBatch(t *testing.T) {
	t.Parallel()

	failing := batchContext(failingWriter{})
	failing.saveProgress(context.Background(), failing.Manga)

	mem := newMemStore()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	cut := batchContext(mem)
	cut.saveProgress(ctx, cut.Manga)
	if len(mem.files) != 0 {
		t.Errorf("files = %d, want nothing saved after the cutoff", len(mem.files))
	}
}
