// Command backfill-status creates the Firestore job status document of every ap-story job that
// has none, from what the job left in GCS (status.json, comic_state.json).
//
// It is a one-off for the move from GCS status files to Firestore: jobs made before the move
// have no document, so they would be missing from the works listing, which is a Firestore query.
// It never overwrites a document, so it is safe to run again, and safe to run while the service
// is writing its own documents.
//
// It is not part of the service image (the Dockerfile builds ./main.go only).
//
//	go run ./cmd/backfill-status -project <id> -bucket <bucket>          # dry run: print, write nothing
//	go run ./cmd/backfill-status -project <id> -bucket <bucket> -apply   # create the missing documents
//
// Credentials are Application Default Credentials: read on the bucket, and read/write on
// Firestore (roles/datastore.user) for -apply (read alone for a dry run).
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"strings"

	"cloud.google.com/go/firestore"
	"google.golang.org/grpc/codes"
	grpcstatus "google.golang.org/grpc/status"

	"github.com/shouni/gcp-kit/jobstatus"
	"github.com/shouni/go-remote-io/remoteio"
	"github.com/shouni/go-remote-io/remoteio/gcs"

	"github.com/shouni/ap-story/internal/domain"
	"github.com/shouni/ap-story/internal/repository"
)

func main() {
	if err := runWithSignals(); err != nil {
		slog.Error("backfill-status failed", "error", err)
		os.Exit(1)
	}
}

func runWithSignals() error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	return run(ctx, os.Args[1:], os.Stdout)
}

func run(ctx context.Context, args []string, out io.Writer) error {
	fs := flag.NewFlagSet("backfill-status", flag.ContinueOnError)
	project := fs.String("project", os.Getenv("GCP_PROJECT_ID"), "GCP project ID (default $GCP_PROJECT_ID)")
	database := fs.String("database", envOr("FIRESTORE_DATABASE", "job-status"), "Firestore database (default $FIRESTORE_DATABASE, else job-status)")
	bucket := fs.String("bucket", os.Getenv("STORY_BUCKET"), "artifact bucket, without gs:// (default $STORY_BUCKET)")
	apply := fs.Bool("apply", false, "create the missing documents (without it, only print what would be created)")
	jobs := fs.String("jobs", "", "comma-separated job IDs to limit the run to (default: every job in the bucket)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	*bucket = remoteio.NormalizeBucketName(*bucket)
	if *project == "" || *bucket == "" || *database == "" {
		return errors.New("-project, -bucket and -database are required")
	}

	storage, err := gcs.New(ctx)
	if err != nil {
		return fmt.Errorf("open GCS: %w", err)
	}
	defer func() { _ = storage.Close() }()
	st, err := storage.Store()
	if err != nil {
		return fmt.Errorf("open the GCS store: %w", err)
	}

	factory, err := jobstatus.New(ctx, jobstatus.WithProjectID(*project), jobstatus.WithDatabase(*database))
	if err != nil {
		return fmt.Errorf("open Firestore: %w", err)
	}
	defer func() { _ = factory.Close() }()
	client, err := factory.Client()
	if err != nil {
		return err
	}

	mode := "dry run: nothing is written; pass -apply to create"
	if *apply {
		mode = "apply: creating missing documents"
	}
	_, _ = fmt.Fprintf(out, "# project=%s database=%s collection=%s bucket=%s (%s)\n",
		*project, *database, repository.StatusCollection, *bucket, mode)

	b := backfill{
		store:  st,
		docs:   firestoreDocs{collection: client.Collection(repository.StatusCollection)},
		bucket: *bucket,
		apply:  *apply,
		out:    out,
		only:   splitList(*jobs),
	}
	sum, err := b.run(ctx)
	if err != nil {
		return err
	}
	verb := "would create"
	if *apply {
		verb = "created"
	}
	_, _ = fmt.Fprintf(out, "# jobs=%d %s=%d exists=%d skip=%d errors=%d\n", sum.Jobs, verb, sum.Create, sum.Exists, sum.Skip, sum.Errors)
	if sum.Errors > 0 {
		return fmt.Errorf("%d jobs failed; run again to retry them", sum.Errors)
	}
	return nil
}

// firestoreDocs is statusDocs on the ap-story collection.
//
// It writes with the raw client rather than jobstatus.Store.Save, which stamps updated_at with
// the current time; a backfilled document keeps the time its job last changed.
type firestoreDocs struct {
	collection *firestore.CollectionRef
}

func (d firestoreDocs) Exists(ctx context.Context, jobID string) (bool, error) {
	_, err := d.collection.Doc(jobID).Get(ctx)
	switch {
	case err == nil:
		return true, nil
	case grpcstatus.Code(err) == codes.NotFound:
		return false, nil
	default:
		return false, err
	}
}

func (d firestoreDocs) Create(ctx context.Context, jobID string, status domain.JobStatus) error {
	// Create fails when the document exists, so the check and the write cannot race the service.
	if _, err := d.collection.Doc(jobID).Create(ctx, status); err != nil {
		if grpcstatus.Code(err) == codes.AlreadyExists {
			return errAlreadyExists
		}
		return err
	}
	return nil
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func splitList(s string) []string {
	var out []string
	for _, part := range strings.Split(s, ",") {
		if part = strings.TrimSpace(part); part != "" {
			out = append(out, part)
		}
	}
	return out
}
