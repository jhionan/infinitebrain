package broker_test

import (
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/rian/infinite_brain/internal/broker"
	"github.com/rian/infinite_brain/pkg/apperr"
)

const leasedBranch = "ib/daas-12/task-3-a1"

type fixture struct {
	now   time.Time
	lease broker.TaskLeaseSnapshot
	req   broker.ExecutionRequest
}

// validPush returns a lease and a push request that AuthorizeRequest accepts.
// Each test changes one thing about it.
func validPush() *fixture {
	now := time.Date(2026, time.December, 16, 12, 0, 0, 0, time.UTC)
	projectID, taskID, agentID := uuid.New(), uuid.New(), uuid.New()
	return &fixture{
		now: now,
		lease: broker.TaskLeaseSnapshot{
			ProjectID:          projectID,
			TaskID:             taskID,
			AgentID:            agentID,
			Status:             broker.LeaseStatusActive,
			ExpiresAt:          now.Add(time.Minute),
			ActiveFencingToken: 7,
			AllowedCaps:        []broker.Capability{broker.CapGitPushBranch, broker.CapEvidencePresignPut},
			AllowedWriteScope:  []string{"internal/billing/**", "db/migrations/*billing*.sql"},
			ExpectedBranch:     leasedBranch,
		},
		req: broker.ExecutionRequest{
			ProjectID:    projectID,
			TaskID:       taskID,
			AgentID:      agentID,
			FencingToken: 7,
			Capability:   broker.CapGitPushBranch,
			Resource:     leasedBranch,
			ChangedFiles: []string{"internal/billing/invoice.go", "internal/billing/sub/calc.go"},
		},
	}
}

func TestAuthorizeRequest_Allows(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(*fixture)
	}{
		{"push inside write_scope", func(*fixture) {}},
		{"open PR from the leased branch", func(f *fixture) {
			f.lease.AllowedCaps = []broker.Capability{broker.CapGitHubOpenPR}
			f.req.Capability = broker.CapGitHubOpenPR
			f.req.ChangedFiles = nil
		}},
		{"evidence upload for a task without branch or write_scope", func(f *fixture) {
			f.lease.ExpectedBranch = ""
			f.lease.AllowedWriteScope = nil
			f.req.Capability = broker.CapEvidencePresignPut
			f.req.Resource = ""
			f.req.ChangedFiles = nil
		}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := validPush()
			tt.mutate(f)
			if err := broker.AuthorizeRequest(&f.req, &f.lease, f.now); err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
		})
	}
}

func TestAuthorizeRequest_Denies(t *testing.T) {
	tests := []struct {
		name    string
		mutate  func(*fixture)
		wantErr error
	}{
		{"stale fencing token", func(f *fixture) { f.req.FencingToken = 6 }, apperr.ErrPreconditionFailed},
		{"unissued fencing token", func(f *fixture) {
			f.req.FencingToken, f.lease.ActiveFencingToken = 0, 0
		}, apperr.ErrPreconditionFailed},
		{"missing project", func(f *fixture) { f.req.ProjectID, f.lease.ProjectID = uuid.Nil, uuid.Nil }, apperr.ErrForbidden},
		{"missing task", func(f *fixture) { f.req.TaskID, f.lease.TaskID = uuid.Nil, uuid.Nil }, apperr.ErrForbidden},
		{"missing agent", func(f *fixture) { f.req.AgentID, f.lease.AgentID = uuid.Nil, uuid.Nil }, apperr.ErrForbidden},
		{"PR from another branch", func(f *fixture) {
			f.lease.AllowedCaps = []broker.Capability{broker.CapGitHubOpenPR}
			f.req.Capability = broker.CapGitHubOpenPR
			f.req.Resource = "other"
		}, apperr.ErrForbidden},
		{"PR without a leased branch", func(f *fixture) {
			f.lease.AllowedCaps = []broker.Capability{broker.CapGitHubOpenPR}
			f.req.Capability = broker.CapGitHubOpenPR
			f.lease.ExpectedBranch, f.req.Resource = "", ""
		}, apperr.ErrForbidden},
		{"capability not allowed", func(f *fixture) { f.req.Capability = broker.CapGitHubOpenPR }, apperr.ErrForbidden},
		{"push to main", func(f *fixture) { f.req.Resource = "main" }, apperr.ErrForbidden},
		{"edit outside write_scope", func(f *fixture) { f.req.ChangedFiles = []string{"internal/auth/middleware.go"} }, apperr.ErrForbidden},

		{"lease without a branch", func(f *fixture) { f.lease.ExpectedBranch = "" }, apperr.ErrForbidden},
		{"lease and request both without a branch", func(f *fixture) {
			f.lease.ExpectedBranch = ""
			f.req.Resource = ""
		}, apperr.ErrForbidden},
		{"task without write_scope", func(f *fixture) { f.lease.AllowedWriteScope = nil }, apperr.ErrForbidden},
		{"push without changed files", func(f *fixture) { f.req.ChangedFiles = nil }, apperr.ErrForbidden},

		{"another agent's lease", func(f *fixture) { f.req.AgentID = uuid.New() }, apperr.ErrForbidden},
		{"another task's lease", func(f *fixture) { f.req.TaskID = uuid.New() }, apperr.ErrForbidden},
		{"another project's lease", func(f *fixture) { f.req.ProjectID = uuid.New() }, apperr.ErrForbidden},
		{"lease no longer active", func(f *fixture) { f.lease.Status = "released" }, apperr.ErrPreconditionFailed},
		{"lease status not loaded", func(f *fixture) { f.lease.Status = "" }, apperr.ErrPreconditionFailed},
		{"lease expired but not reaped yet", func(f *fixture) { f.lease.ExpiresAt = f.now }, apperr.ErrPreconditionFailed},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := validPush()
			tt.mutate(f)
			if err := broker.AuthorizeRequest(&f.req, &f.lease, f.now); !errors.Is(err, tt.wantErr) {
				t.Fatalf("err = %v, want %v", err, tt.wantErr)
			}
		})
	}
}

func TestValidateChangedFiles_RepositoryGlobs(t *testing.T) {
	for _, tt := range []struct {
		scope, file string
		allowed     bool
	}{
		{"**", "docs/readme.md", true},
		{"./**", "a/b/c.go", true},
		{"././internal//billing/./**", "internal/billing/a.go", true},
		{"internal/*/**", "internal/billing/sub/a.go", true},
		{"internal/**/a.go", "internal/a.go", true},
		{"internal/**/a.go", "internal/billing/sub/a.go", true},
		{"internal/**/a.go", "internal/billing/sub/b.go", false},
		{"internal/*", "internal/billing/a.go", false},
		{"internal/[ab]/*.go", "internal/a/x.go", true},
		{"internal/billing/**", "internal/billing2/a.go", false},
		{"  ", "a.go", false},
		{"**", "", false},
		{"**", "/a.go", false},
		{"**", "../a.go", false},
		{"a/../**", "a.go", false},
	} {
		t.Run(tt.scope+" vs "+tt.file, func(t *testing.T) {
			err := broker.ValidateChangedFiles([]string{tt.file}, []string{tt.scope})
			if (err == nil) != tt.allowed || (err != nil && !errors.Is(err, apperr.ErrForbidden)) {
				t.Fatalf("ValidateChangedFiles = %v, want allowed=%v", err, tt.allowed)
			}
		})
	}
}
