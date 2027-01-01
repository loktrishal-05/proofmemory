package meko

import (
	"errors"
	"testing"
)

func TestUploadErrorReportsOnlyStageAndStatus(t *testing.T) {
	const stage = "request a Meko upload ticket"
	for _, tc := range []struct {
		err  error
		want string
	}{
		{&MekoUnavailable{Message: "private-key-in-reply", status: 403}, "Could not request a Meko upload ticket (HTTP 403)."},
		{errors.New("private-signature-in-url"), "Could not request a Meko upload ticket."},
	} {
		if got := uploadError(stage, tc.err).Error(); got != tc.want {
			t.Errorf("got %q, want %q", got, tc.want)
		}
	}
}
