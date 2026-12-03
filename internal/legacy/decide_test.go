package legacy

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestDecide(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		state objectState
		want  action
	}{
		{
			name:  "no ngrok finalizer",
			state: objectState{hasNgrokFinalizer: false, deleting: true, hasRemoteIDKind: true, legacyID: "ipp_1", twinExists: true},
			want:  actionNone,
		},
		{
			name:  "live object",
			state: objectState{hasNgrokFinalizer: true, hasRemoteIDKind: true, legacyID: "ipp_1"},
			want:  actionRelease,
		},
		{
			name:  "live object whose twin has no ID yet",
			state: objectState{hasNgrokFinalizer: true, hasRemoteIDKind: true, legacyID: "ipp_1", twinExists: true},
			want:  actionRelease,
		},
		{
			name:  "deleting, kind has no remote ID",
			state: objectState{hasNgrokFinalizer: true, deleting: true, hasRemoteIDKind: false, twinExists: true},
			want:  actionRelease,
		},
		{
			name:  "deleting, legacy status.id empty",
			state: objectState{hasNgrokFinalizer: true, deleting: true, hasRemoteIDKind: true, twinExists: true},
			want:  actionRelease,
		},
		{
			name:  "deleting, legacy has an ID, v1 twin missing",
			state: objectState{hasNgrokFinalizer: true, deleting: true, hasRemoteIDKind: true, legacyID: "ipp_1"},
			want:  actionReleaseOrphan,
		},
		{
			name:  "deleting, legacy has an ID, v1 twin has an ID",
			state: objectState{hasNgrokFinalizer: true, deleting: true, hasRemoteIDKind: true, legacyID: "ipp_1", twinExists: true, twinID: "ipp_1"},
			want:  actionRelease,
		},
		{
			name:  "deleting, legacy has an ID, v1 twin has a different ID",
			state: objectState{hasNgrokFinalizer: true, deleting: true, hasRemoteIDKind: true, legacyID: "ipp_1", twinExists: true, twinID: "ipp_2"},
			want:  actionRelease,
		},
		{
			name:  "deleting, legacy has an ID, v1 twin exists with no ID",
			state: objectState{hasNgrokFinalizer: true, deleting: true, hasRemoteIDKind: true, legacyID: "ipp_1", twinExists: true},
			want:  actionWaitForTwin,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tc.want, decide(tc.state), "got %s", decide(tc.state))
		})
	}
}
