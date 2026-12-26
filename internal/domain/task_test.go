package domain

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestValidateSubmissionRequiresJobID(t *testing.T) {
	t.Parallel()

	task := Task{Command: TaskCommandComposeComic, SourceText: "text"}
	if err := task.ValidateSubmission(); err == nil {
		t.Error("ValidateSubmission without job_id succeeded, want error")
	}

	task.JobID = "../escape"
	if err := task.ValidateSubmission(); err == nil {
		t.Error("ValidateSubmission with invalid job_id succeeded, want error")
	}
}

func TestValidateSubmissionComposeComic(t *testing.T) {
	t.Parallel()

	base := Task{Command: TaskCommandComposeComic, JobID: "job-1"}
	if err := base.ValidateSubmission(); err == nil {
		t.Error("ValidateSubmission without source succeeded, want error")
	}

	withURL := base
	withURL.SourceURL = "gs://bucket/article.md"
	if err := withURL.ValidateSubmission(); err != nil {
		t.Errorf("ValidateSubmission with SourceURL failed: %v", err)
	}

	withText := base
	withText.SourceText = "元文章"
	if err := withText.ValidateSubmission(); err != nil {
		t.Errorf("ValidateSubmission with SourceText failed: %v", err)
	}
}

func TestValidateSubmissionPerCommandRequiredFields(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name    string
		task    Task
		wantErr bool
	}{
		{"chapter script missing chapter_id", Task{Command: TaskCommandRegenerateChapterScript, JobID: "job-1"}, true},
		{"chapter script ok", Task{Command: TaskCommandRegenerateChapterScript, JobID: "job-1", ChapterID: "ch01"}, false},
		{"design sheet missing character_ids", Task{Command: TaskCommandGenerateDesignSheet, JobID: "job-1"}, true},
		{"design sheet ok", Task{Command: TaskCommandGenerateDesignSheet, JobID: "job-1", CharacterIDs: []string{"sora"}}, false},
		{"design sheet reference override empty ok", Task{Command: TaskCommandGenerateDesignSheet, JobID: "job-1", CharacterIDs: []string{"sora"}, ReferenceURLOverride: ""}, false},
		{"design sheet reference override https png ok", Task{Command: TaskCommandGenerateDesignSheet, JobID: "job-1", CharacterIDs: []string{"sora"}, ReferenceURLOverride: "https://example.com/reference.png"}, false},
		{"design sheet reference override gs webp ok", Task{Command: TaskCommandGenerateDesignSheet, JobID: "job-1", CharacterIDs: []string{"sora"}, ReferenceURLOverride: "gs://bucket/reference.webp"}, false},
		{"design sheet reference override non-image extension", Task{Command: TaskCommandGenerateDesignSheet, JobID: "job-1", CharacterIDs: []string{"sora"}, ReferenceURLOverride: "https://example.com/reference.pdf"}, true},
		{"design sheet reference override no scheme", Task{Command: TaskCommandGenerateDesignSheet, JobID: "job-1", CharacterIDs: []string{"sora"}, ReferenceURLOverride: "example.com/reference.png"}, true},
		{"design sheet reference override not a url", Task{Command: TaskCommandGenerateDesignSheet, JobID: "job-1", CharacterIDs: []string{"sora"}, ReferenceURLOverride: "not a url"}, true},
		{"panel missing panel_id", Task{Command: TaskCommandRegeneratePanel, JobID: "job-1"}, true},
		{"panel ok", Task{Command: TaskCommandRegeneratePanel, JobID: "job-1", PanelID: "ch01-p01"}, false},
		{"page missing page", Task{Command: TaskCommandRegeneratePage, JobID: "job-1"}, true},
		{"page zero", Task{Command: TaskCommandRegeneratePage, JobID: "job-1", Page: 0}, true},
		{"page ok", Task{Command: TaskCommandRegeneratePage, JobID: "job-1", Page: 1}, false},
		{"unknown command", Task{Command: "unknown", JobID: "job-1"}, true},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.task.ValidateSubmission()
			if (err != nil) != tt.wantErr {
				t.Errorf("ValidateSubmission() error = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}

func TestTaskNameIsDeterministicAndTargetsAreDistinct(t *testing.T) {
	t.Parallel()

	submittedAt := time.Date(2026, 7, 31, 10, 0, 0, 0, time.UTC) // t1785492000

	cases := []struct {
		name string
		task Task
		want string
	}{
		{
			"compose_comic has no target and no submission suffix",
			Task{Command: TaskCommandComposeComic, JobID: "job-1", CreatedAt: submittedAt},
			"job-1-compose_comic",
		},
		{
			"chapter script includes chapter id",
			Task{Command: TaskCommandRegenerateChapterScript, JobID: "job-1", ChapterID: "ch01", CreatedAt: submittedAt},
			"job-1-regenerate_chapter_script-ch01-t1785492000",
		},
		{
			"design sheet includes joined character ids",
			Task{Command: TaskCommandGenerateDesignSheet, JobID: "job-1", CharacterIDs: []string{"sora", "riku"}, CreatedAt: submittedAt},
			"job-1-generate_design_sheet-sora_riku-t1785492000",
		},
		{
			"a look's separator is not allowed in a task name",
			Task{Command: TaskCommandGenerateDesignSheet, JobID: "job-1", CharacterIDs: []string{"sora@winter"}, CreatedAt: submittedAt},
			"job-1-generate_design_sheet-sora_winter-t1785492000",
		},
		{
			"panel includes panel id",
			Task{Command: TaskCommandRegeneratePanel, JobID: "job-1", PanelID: "ch01-p03", CreatedAt: submittedAt},
			"job-1-regenerate_panel-ch01-p03-t1785492000",
		},
		{
			"page includes page number",
			Task{Command: TaskCommandRegeneratePage, JobID: "job-1", Page: 2, CreatedAt: submittedAt},
			"job-1-regenerate_page-p2-t1785492000",
		},
		{
			"render_comic has no target beyond the submission",
			Task{Command: TaskCommandRenderComic, JobID: "job-1", CreatedAt: submittedAt},
			"job-1-render_comic-t1785492000",
		},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.task.TaskName(); got != tt.want {
				t.Errorf("TaskName() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestTaskNameDiffersAcrossDifferentTargetsOfSameJobAndCommand(t *testing.T) {
	t.Parallel()

	a := Task{Command: TaskCommandRegeneratePanel, JobID: "job-1", PanelID: "ch01-p01"}
	b := Task{Command: TaskCommandRegeneratePanel, JobID: "job-1", PanelID: "ch01-p02"}
	if a.TaskName() == b.TaskName() {
		t.Errorf("different panels produced the same TaskName: %q", a.TaskName())
	}
}

func TestRenderComicValidation(t *testing.T) {
	// render_comic targets the whole state, so it needs no input besides job_id
	task := Task{Command: TaskCommandRenderComic, JobID: "job-abc"}
	if err := task.ValidateSubmission(); err != nil {
		t.Errorf("ValidateSubmission() = %v, want nil", err)
	}

	missing := Task{Command: TaskCommandRenderComic}
	if err := missing.ValidateSubmission(); err == nil {
		t.Error("render_comic without job_id was accepted")
	}
}

func TestTaskNameDiffersPerSubmissionForRepeatableCommands(t *testing.T) {
	t.Parallel()

	// Resubmitting to the same target (resuming, and "I don't like it, once more")
	// must not be silently dropped by Cloud Tasks deduplication.
	bases := []Task{
		{Command: TaskCommandRenderComic, JobID: "job-abc"},
		{Command: TaskCommandRegenerateChapterScript, JobID: "job-abc", ChapterID: "ch02"},
		{Command: TaskCommandRegeneratePanel, JobID: "job-abc", PanelID: "ch02-p07"},
		{Command: TaskCommandRegeneratePage, JobID: "job-abc", Page: 3},
		{Command: TaskCommandGenerateDesignSheet, JobID: "job-abc", CharacterIDs: []string{"sora"}},
	}
	for _, base := range bases {
		t.Run(string(base.Command), func(t *testing.T) {
			first := base
			first.CreatedAt = time.Date(2026, 7, 31, 10, 0, 0, 0, time.UTC)
			second := base
			second.CreatedAt = time.Date(2026, 7, 31, 10, 5, 0, 0, time.UTC)

			if first.TaskName() == second.TaskName() {
				t.Errorf("different enqueue times produced the same task name: %q", first.TaskName())
			}

			// An identical submission (the same time) is still merged into one, as before
			same := base
			same.CreatedAt = first.CreatedAt
			if first.TaskName() != same.TaskName() {
				t.Errorf("the name changed for an identical submission: %q vs %q", first.TaskName(), same.TaskName())
			}
		})
	}
}

func TestComposeComicTaskNameIgnoresSubmissionTime(t *testing.T) {
	t.Parallel()

	// compose_comic mints a new job ID on every enqueue, so its name already changes per
	// enqueue. Mixing in the time would stop even a resend of the same request from being deduplicated.
	base := Task{Command: TaskCommandComposeComic, JobID: "job-abc"}

	first := base
	first.CreatedAt = time.Date(2026, 7, 31, 10, 0, 0, 0, time.UTC)
	retried := base
	retried.CreatedAt = time.Date(2026, 7, 31, 10, 5, 0, 0, time.UTC)

	if first.TaskName() != retried.TaskName() {
		t.Errorf("a resend of the same job became a different task: %q vs %q", first.TaskName(), retried.TaskName())
	}
}

func TestComposeKeyframesValidation(t *testing.T) {
	t.Parallel()
	jobID, err := NewJobID()
	if err != nil {
		t.Fatalf("NewJobID: %v", err)
	}
	cut := func(id string) KeyframeCut { return KeyframeCut{ID: id, VisualAnchor: "a still"} }
	tooMany := make([]KeyframeCut, MaxKeyframeCuts+1)
	for i := range tooMany {
		tooMany[i] = cut(fmt.Sprintf("c%02d", i))
	}
	for name, tc := range map[string]struct {
		cuts  []KeyframeCut
		ratio string
		ok    bool
	}{
		"one cut":          {cuts: []KeyframeCut{cut("a")}, ok: true},
		"at the cap":       {cuts: tooMany[:MaxKeyframeCuts], ratio: "9:16", ok: true},
		"landscape":        {cuts: []KeyframeCut{cut("a")}, ratio: "16:9", ok: true},
		"no cuts":          {},
		"over the cap":     {cuts: tooMany},
		"blank ID":         {cuts: []KeyframeCut{cut(" ")}},
		"duplicate ID":     {cuts: []KeyframeCut{cut("a"), cut("a")}},
		"over-long ID":     {cuts: []KeyframeCut{cut(strings.Repeat("x", 65))}},
		"no anchor":        {cuts: []KeyframeCut{{ID: "a"}}},
		"unsupported size": {cuts: []KeyframeCut{cut("a")}, ratio: "2:1"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			task := Task{Command: TaskCommandComposeKeyframes, JobID: jobID, Cuts: tc.cuts, AspectRatio: tc.ratio}
			if err := task.ValidateSubmission(); (err == nil) != tc.ok {
				t.Errorf("ValidateSubmission() = %v, want ok=%v", err, tc.ok)
			}
		})
	}
}

// A comic keeps refusing 16:9; only keyframes take it.
func TestComicsStillRefuseLandscape(t *testing.T) {
	t.Parallel()
	jobID, _ := NewJobID()
	task := Task{Command: TaskCommandComposeComic, JobID: jobID, SourceText: "x", AspectRatio: "16:9"}
	if err := task.ValidateSubmission(); err == nil {
		t.Error("a 16:9 comic was accepted")
	}
}

func TestKeyframeJobsHaveTheirOwnKind(t *testing.T) {
	t.Parallel()
	status := NewJobStatus(Task{Command: TaskCommandComposeKeyframes, JobID: "job", Title: " Night drive ", StyleMode: "cel"}, JobStateQueued)
	if status.Kind != JobKindKeyframes || status.Title != "Night drive" || status.StyleMode != "cel" {
		t.Errorf("status = %+v, want kind keyframes with the title and style", status)
	}
	if !slices.Contains(ListableJobKinds(), JobKindKeyframes) || slices.Contains(ListableJobKinds(), JobKindDesignSheet) {
		t.Errorf("ListableJobKinds() = %v, want comic and keyframes only", ListableJobKinds())
	}
}

func TestValidateSubmissionPageCompositionAndRelettering(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		task Task
		ok   bool
	}{
		"compose layout":    {Task{Command: TaskCommandComposeComic, JobID: "j", SourceText: "x", PageComposition: "layout"}, true},
		"compose unknown":   {Task{Command: TaskCommandComposeComic, JobID: "j", SourceText: "x", PageComposition: "collage"}, false},
		"duplicate layout":  {Task{Command: TaskCommandDuplicateComic, JobID: "j", SourceJobID: "s", PageComposition: "layout"}, true},
		"duplicate unknown": {Task{Command: TaskCommandDuplicateComic, JobID: "j", SourceJobID: "s", PageComposition: "x"}, false},
		"reletter all":      {Task{Command: TaskCommandReletterPages, JobID: "j"}, true},
		"reletter pages":    {Task{Command: TaskCommandReletterPages, JobID: "j", Pages: []int{1, 3}}, true},
		"reletter page 0":   {Task{Command: TaskCommandReletterPages, JobID: "j", Pages: []int{0}}, false},
	} {
		if err := tc.task.ValidateSubmission(); (err == nil) != tc.ok {
			t.Errorf("%s: err = %v, want ok %v", name, err, tc.ok)
		}
	}
	a := Task{Command: TaskCommandReletterPages, JobID: "j", Pages: []int{1}}
	b := Task{Command: TaskCommandReletterPages, JobID: "j", Pages: []int{2}}
	if a.TaskName() == b.TaskName() {
		t.Error("relettering different pages in the same second shares a task name")
	}
}
