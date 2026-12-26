package handlers

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/shouni/ap-story/internal/domain"
)

func TestEnqueueDesignSheetSuccess(t *testing.T) {
	t.Parallel()

	q := &fakeTaskQueue{}
	h := newTestHandler(t, q)

	body := `{"character_ids": ["sora"], "aspect_ratio": "1:1"}`
	req := httptest.NewRequest(http.MethodPost, "/jobs", bytes.NewBufferString(body))
	rec := httptest.NewRecorder()

	h.createDesignSheetJSON(rec, req)

	if rec.Code != http.StatusAccepted {
		t.Fatalf("status = %d, want %d; body: %s", rec.Code, http.StatusAccepted, rec.Body.String())
	}
	if q.called != 1 {
		t.Fatalf("Enqueue called %d times, want 1", q.called)
	}
	if q.lastTask.Command != domain.TaskCommandGenerateDesignSheet {
		t.Errorf("Command = %q, want %q", q.lastTask.Command, domain.TaskCommandGenerateDesignSheet)
	}
	if len(q.lastTask.CharacterIDs) != 1 || q.lastTask.CharacterIDs[0] != "sora" {
		t.Errorf("CharacterIDs = %v, want [sora]", q.lastTask.CharacterIDs)
	}
	if q.lastTask.AspectRatio != "1:1" {
		t.Errorf("AspectRatio = %q, want 1:1", q.lastTask.AspectRatio)
	}

	var resp enqueueResponse
	if err := json.NewDecoder(rec.Body).Decode(&resp); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}
	if resp.Status != "queued" || resp.JobID != q.lastTask.JobID {
		t.Errorf("response = %+v, want status=queued job_id=%s", resp, q.lastTask.JobID)
	}
}

func TestEnqueueDesignSheetRejectsMissingCharacterIDs(t *testing.T) {
	t.Parallel()

	q := &fakeTaskQueue{}
	h := newTestHandler(t, q)

	req := httptest.NewRequest(http.MethodPost, "/jobs", bytes.NewBufferString(`{}`))
	rec := httptest.NewRecorder()

	h.createDesignSheetJSON(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want %d", rec.Code, http.StatusBadRequest)
	}
	if q.called != 0 {
		t.Error("Enqueue was called despite invalid submission")
	}
}

func TestEnqueueDesignSheetRejectsInvalidJSON(t *testing.T) {
	t.Parallel()

	h := newTestHandler(t, &fakeTaskQueue{})
	req := httptest.NewRequest(http.MethodPost, "/jobs", bytes.NewBufferString(`not json`))
	rec := httptest.NewRecorder()

	h.createDesignSheetJSON(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want %d", rec.Code, http.StatusBadRequest)
	}
}

func TestEnqueueDesignSheetReturns500OnQueueFailure(t *testing.T) {
	t.Parallel()

	q := &fakeTaskQueue{err: context.DeadlineExceeded}
	h := newTestHandler(t, q)

	req := httptest.NewRequest(http.MethodPost, "/jobs", bytes.NewBufferString(`{"character_ids": ["sora"]}`))
	rec := httptest.NewRecorder()

	h.createDesignSheetJSON(rec, req)

	if rec.Code != http.StatusInternalServerError {
		t.Errorf("status = %d, want %d", rec.Code, http.StatusInternalServerError)
	}
}

// Expressions reach the task with their line breaks folded, and are refused with another layout,
// where they would be ignored and the wrong sheet paid for.
func TestEnqueueDesignSheetExpressions(t *testing.T) {
	t.Parallel()

	post := func(body string) (int, *fakeTaskQueue) {
		q := &fakeTaskQueue{}
		rec := httptest.NewRecorder()
		newTestHandler(t, q).createDesignSheetJSON(rec, httptest.NewRequest(http.MethodPost, "/jobs", bytes.NewBufferString(body)))
		return rec.Code, q
	}

	code, q := post(`{"character_ids": ["sora"], "layout": "expressions", "expressions": ["tired,\n  eyelids lowered", "relieved"]}`)
	if code != http.StatusAccepted {
		t.Fatalf("status = %d, want %d", code, http.StatusAccepted)
	}
	if want := []string{"tired, eyelids lowered", "relieved"}; !slices.Equal(q.lastTask.Expressions, want) {
		t.Errorf("Expressions = %q, want %q", q.lastTask.Expressions, want)
	}

	code, q = post(`{"character_ids": ["sora"], "layout": "portrait", "expressions": ["tired", "relieved"]}`)
	if code != http.StatusBadRequest || q.called != 0 {
		t.Errorf("another layout: status = %d, enqueued %d times, want 400 and none", code, q.called)
	}
}
