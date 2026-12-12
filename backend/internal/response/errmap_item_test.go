package response

import (
	"net/http"
	"testing"

	"lsdb-go/backend/internal/service"
)

func TestMapErrorItemRenameSentinels(t *testing.T) {
	cases := []struct {
		err    error
		status int
		msg    string
	}{
		{service.ErrItemRenameInvalidName, http.StatusBadRequest, "item name is required"},
		{service.ErrItemRenameSourceMissing, http.StatusConflict, "item source folder does not exist"},
		{service.ErrItemRenameTargetExists, http.StatusConflict, "item target folder already exists"},
		{service.ErrReferenceItemNotFound, http.StatusBadRequest, "reference item not found"},
		{service.ErrReferenceSelfTarget, http.StatusBadRequest, "cannot reference the current item"},
		{service.ErrInvalidReferenceID, http.StatusBadRequest, "reference_id must be a positive integer or null"},
	}
	for _, tc := range cases {
		status, _, msg := mapError(tc.err)
		if status != tc.status || msg != tc.msg {
			t.Fatalf("mapError(%v) = %d %q, want %d %q", tc.err, status, msg, tc.status, tc.msg)
		}
	}
}
