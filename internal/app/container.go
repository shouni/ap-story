// Package app provides the DI container that assembles and holds the application's dependencies.
package app

import (
	"io"
	"log/slog"

	characterkit "github.com/shouni/go-character-kit/character"
	"github.com/shouni/go-http-kit/httpkit"
	"github.com/shouni/go-remote-io/remoteio"

	"github.com/shouni/ap-story/internal/config"
	"github.com/shouni/ap-story/internal/domain"
	"github.com/shouni/gcp-kit/auth/session"
)

// Container holds the application's dependencies (the DI container).
type Container struct {
	Config *config.Config
	// I/O and Storage
	// Store is the window for reads, writes, listings and signing. Its lifetime belongs to the factory.
	Store remoteio.Store
	// Pipeline is the worker pipeline that runs the go-comic-kit operation selected by the Task's
	// command. It holds the operations itself, rebuilt when the roster is reloaded, so the
	// Container keeps no fixed set of them.
	Pipeline domain.Pipeline
	// TaskQueue enqueues asynchronous jobs (Task) onto Cloud Tasks.
	TaskQueue domain.TaskQueue
	// SessionStore is where login sessions are kept. Only the web face has one.
	SessionStore session.Store
	// Repository lists, reads and deletes the comic history.
	Repository domain.ComicRepository
	// JobStatus records and reads job progress (Firestore, one document per job). It is the
	// *jobstatus.Store itself, so the worker's Recorder finds its transactional Modify.
	JobStatus domain.JobStatusStore
	// Characters holds the go-character-kit character definitions. They are reloaded while the
	// service runs (CHARACTERS_RELOAD_INTERVAL), so consumers call Current once per request or job.
	Characters *characterkit.Live
	// HTTPClient is the general-purpose client for outbound HTTP (go-web-reader and so on).
	HTTPClient httpkit.HTTPClient
	// Closers are the resources opened during assembly; Container.Close closes them together.
	// Close does not look at individual fields so that a new resource only needs the builder
	// to append it.
	Closers []io.Closer
}

// Close safely releases every external connection the Container holds.
//
// It returns no error because its only caller is the single defer in server.Run, and a
// returned error would have nowhere to go but slog.Error.
func (c *Container) Close() {
	for _, closer := range c.Closers {
		if closer == nil {
			continue
		}
		if err := closer.Close(); err != nil {
			slog.Error("failed to close resource", "error", err)
		}
	}
}
