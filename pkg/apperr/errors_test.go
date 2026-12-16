package apperr_test

import (
	"errors"
	"testing"

	connect "connectrpc.com/connect/v2"

	"github.com/rian/infinite_brain/pkg/apperr"
)

func TestDomainError_ToConnectError_MapsExpectedCodes(t *testing.T) {
	tests := []struct {
		name     string
		err      error
		wantCode connect.Code
	}{
		{"validation", apperr.ErrValidation.WithMessage("bad input"), connect.CodeInvalidArgument},
		{"not found", apperr.ErrNotFound, connect.CodeNotFound},
		{"conflict", apperr.ErrConflict, connect.CodeAlreadyExists},
		{"unauthorized", apperr.ErrUnauthorized, connect.CodeUnauthenticated},
		{"forbidden", apperr.ErrForbidden, connect.CodePermissionDenied},
		{"precondition", apperr.ErrPreconditionFailed.WithMessage("stale fencing token"), connect.CodeFailedPrecondition},
		{"budget", apperr.ErrBudgetExceeded, connect.CodeResourceExhausted},
		{"unknown", errors.New("db exploded"), connect.CodeInternal},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := apperr.ToConnectError(tt.err)
			if got.Code() != tt.wantCode {
				t.Errorf("code = %v, want %v", got.Code(), tt.wantCode)
			}
		})
	}
}

func TestDomainError_Is_MatchesWrappedSentinel(t *testing.T) {
	wrapped := apperr.ErrPreconditionFailed.Wrap(errors.New("token 2 != 3"))
	if !errors.Is(wrapped, apperr.ErrPreconditionFailed) {
		t.Errorf("expected wrapped error to match ErrPreconditionFailed")
	}
}
