package repository

import (
	"context"
	"fmt"

	kitcomic "github.com/shouni/go-comic-kit/comic"
	"github.com/shouni/go-comic-kit/store"

	"github.com/shouni/ap-story/internal/domain"
)

// SaveState writes the state back to comic_state.json.
//
// go-comic-kit's store.Save is "always overwrite, always latest" and has no entry for conditional writes
// (GCS's ifGenerationMatch). So when a generation job and an edit run at the same time,
// the later write wins and the earlier change is lost. This race cannot be prevented here, so
// the caller is responsible for refusing edits concurrent with a running job
// (see handlers.UpdateComicScript).
//
// Nothing is written back to the status document: a script edit changes dialogue and chapter
// headings only (domain.ScriptDraft.ApplyTo), none of which the listing shows. An edit that
// starts changing the title or the panel structure has to update the headline here too.
func (r *ComicRepository) SaveState(ctx context.Context, jobID string, state *kitcomic.MangaState) error {
	if err := domain.ValidateJobID(jobID); err != nil {
		return err
	}
	if state == nil {
		return fmt.Errorf("state is required")
	}

	outputDir, err := r.jobOutputDir(jobID)
	if err != nil {
		return err
	}
	if _, err := store.Save(ctx, r.store, state, outputDir); err != nil {
		return fmt.Errorf("failed to save the state (%s): %w", jobID, err)
	}

	return nil
}
