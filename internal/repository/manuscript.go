package repository

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/shouni/ap-story/internal/domain"
)

// GetManuscript reads comics/{jobID}/source.txt. A missing file is "" with no error, since
// most jobs have none; any other failure is returned, so a GCS outage does not read as
// "no line numbers".
func (r *ComicRepository) GetManuscript(ctx context.Context, jobID string) (string, error) {
	if err := domain.ValidateJobID(jobID); err != nil {
		return "", err
	}
	outputDir, err := r.jobOutputDir(jobID)
	if err != nil {
		return "", err
	}
	rc, err := r.store.Open(ctx, domain.ManuscriptPath(outputDir))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", nil
		}
		return "", fmt.Errorf("open the manuscript of %q: %w", jobID, err)
	}
	defer func() { _ = rc.Close() }()

	data, err := io.ReadAll(io.LimitReader(rc, domain.MaxManuscriptBytes+1))
	if err != nil {
		return "", fmt.Errorf("read the manuscript of %q: %w", jobID, err)
	}
	if len(data) > domain.MaxManuscriptBytes {
		return "", fmt.Errorf("the manuscript of %q is over %d bytes", jobID, domain.MaxManuscriptBytes)
	}
	return string(data), nil
}
