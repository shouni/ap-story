package repository

import (
	"testing"
)

// The storage format itself (unrecorded, classification, transactions) is checked in gcp-kit's
// jobstatus. What is ap-story's is the collection: one per service in the shared database.
func TestStatusCollectionIsTheServiceName(t *testing.T) {
	t.Parallel()

	if StatusCollection != "ap-story" {
		t.Errorf("StatusCollection = %q; the infrastructure's index is defined on the ap-story collection", StatusCollection)
	}
	if store := NewJobStatusStore(nil); store == nil {
		t.Fatal("NewJobStatusStore(nil) = nil")
	}
}
