package broker_test

import (
	"errors"
	"testing"

	"github.com/rian/infinite_brain/internal/broker"
	"github.com/rian/infinite_brain/pkg/apperr"
)

func TestAuthorizeRequest_EnforcesFencingCapsBranchAndScope(t *testing.T) {
	lease := broker.TaskLeaseSnapshot{
		ActiveFencingToken: 7,
		AllowedCaps:        []broker.Capability{broker.CapGitPushBranch, broker.CapEvidencePresignPut},
		AllowedWriteScope:  []string{"internal/billing/**", "db/migrations/*billing*.sql"},
		ExpectedBranch:     "ib/daas-12/task-3-a1",
	}

	tests := []struct {
		name    string
		req     broker.ExecutionRequest
		wantErr error
	}{
		{
			name: "valid push inside write_scope",
			req: broker.ExecutionRequest{
				FencingToken: 7,
				Capability:   broker.CapGitPushBranch,
				Resource:     "ib/daas-12/task-3-a1",
				ChangedFiles: []string{"internal/billing/invoice.go", "internal/billing/sub/calc.go"},
			},
		},
		{
			name: "stale fencing token rejected",
			req: broker.ExecutionRequest{
				FencingToken: 6,
				Capability:   broker.CapEvidencePresignPut,
			},
			wantErr: apperr.ErrPreconditionFailed,
		},
		{
			name: "disallowed capability rejected",
			req: broker.ExecutionRequest{
				FencingToken: 7,
				Capability:   broker.CapGitHubOpenPR,
			},
			wantErr: apperr.ErrForbidden,
		},
		{
			name: "push to main rejected",
			req: broker.ExecutionRequest{
				FencingToken: 7,
				Capability:   broker.CapGitPushBranch,
				Resource:     "main",
				ChangedFiles: []string{"internal/billing/invoice.go"},
			},
			wantErr: apperr.ErrForbidden,
		},
		{
			name: "edit outside write_scope rejected",
			req: broker.ExecutionRequest{
				FencingToken: 7,
				Capability:   broker.CapGitPushBranch,
				Resource:     "ib/daas-12/task-3-a1",
				ChangedFiles: []string{"internal/auth/middleware.go"},
			},
			wantErr: apperr.ErrForbidden,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := broker.AuthorizeRequest(&tt.req, &lease)
			if tt.wantErr != nil {
				if !errors.Is(err, tt.wantErr) {
					t.Fatalf("err = %v, want %v", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
		})
	}
}
