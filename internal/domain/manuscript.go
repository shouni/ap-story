package domain

import (
	"strings"

	"github.com/shouni/go-remote-io/remoteio"
)

// manuscriptFileName is the manuscript a work was written from, saved beside its state.
const manuscriptFileName = "source.txt"

// MaxManuscriptBytes bounds a manuscript read back from storage. A song's lyrics are a few KB;
// the bound keeps a mistaken upload from being read whole into the web process.
const MaxManuscriptBytes = 5 << 20

// ManuscriptPath returns the URI of the manuscript under a job's output directory
// (gs://bucket/comics/{jobID}/source.txt).
func ManuscriptPath(outputDir string) string {
	return remoteio.Join(outputDir, manuscriptFileName)
}

// LyricLineIndices finds each lyric in the manuscript and returns its zero-based line index,
// nil where it is not found. A match is exact after trimming both sides, because a video
// pipeline uses the index to look the line's timing up and a near match would time the wrong
// line. Lines are searched from just after the previous match first, so a refrain sung twice
// maps to its second occurrence when the manuscript writes it twice, and only then from the
// start, for a refrain the manuscript writes once.
func LyricLineIndices(manuscript string, lyrics []string) []*int {
	lines := strings.Split(manuscript, "\n")
	for i := range lines {
		lines[i] = strings.TrimSpace(lines[i])
	}
	find := func(text string, from int) int {
		for i := from; i < len(lines); i++ {
			if lines[i] == text {
				return i
			}
		}
		return -1
	}

	indices := make([]*int, len(lyrics))
	next := 0
	for i, lyric := range lyrics {
		text := strings.TrimSpace(lyric)
		if text == "" || manuscript == "" {
			continue
		}
		at := find(text, next)
		if at < 0 {
			at = find(text, 0)
		}
		if at < 0 {
			continue
		}
		indices[i] = &at
		next = at + 1
	}
	return indices
}
