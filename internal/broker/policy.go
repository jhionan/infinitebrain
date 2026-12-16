package broker

import (
	"fmt"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/rian/infinite_brain/pkg/apperr"
)

// LeaseStatus mirrors task_leases.status.
type LeaseStatus string

// LeaseStatusActive is the only status that authorizes brokered actions.
const LeaseStatusActive LeaseStatus = "active"

// TaskLeaseSnapshot represents the active authoritative lease state checked before any brokered action.
type TaskLeaseSnapshot struct {
	ProjectID          uuid.UUID
	TaskID             uuid.UUID
	AgentID            uuid.UUID
	Status             LeaseStatus
	ExpiresAt          time.Time
	ActiveFencingToken int64
	AllowedCaps        []Capability
	AllowedWriteScope  []string
	ExpectedBranch     string
}

// AuthorizeRequest checks that req belongs to the caller's own live lease at now, that its
// fencing token is current, and that the capability, branch, and write_scope allow the action.
func AuthorizeRequest(req *ExecutionRequest, lease *TaskLeaseSnapshot, now time.Time) error {
	if req.ProjectID != lease.ProjectID || req.TaskID != lease.TaskID || req.AgentID != lease.AgentID {
		return apperr.ErrForbidden.WithMessage(
			fmt.Sprintf("agent %s does not hold the lease for task %s", req.AgentID, req.TaskID),
		)
	}
	if lease.Status != LeaseStatusActive || !now.Before(lease.ExpiresAt) {
		return apperr.ErrPreconditionFailed.WithMessage(
			fmt.Sprintf("lease for task %s is no longer active", req.TaskID),
		)
	}
	if req.FencingToken != lease.ActiveFencingToken {
		return apperr.ErrPreconditionFailed.WithMessage(
			fmt.Sprintf("stale fencing token: got %d, active is %d", req.FencingToken, lease.ActiveFencingToken),
		)
	}

	if !slices.Contains(lease.AllowedCaps, req.Capability) {
		return apperr.ErrForbidden.WithMessage(
			fmt.Sprintf("agent is not permitted to invoke capability %q", req.Capability),
		)
	}

	if req.Capability == CapGitPushBranch {
		return authorizePush(req, lease)
	}
	return nil
}

// authorizePush denies by default: a lease without a branch, a task without a write_scope, or a
// push whose changed files are unknown is never authorized.
func authorizePush(req *ExecutionRequest, lease *TaskLeaseSnapshot) error {
	if lease.ExpectedBranch == "" {
		return apperr.ErrForbidden.WithMessage("lease has no branch to push to")
	}
	if req.Resource != lease.ExpectedBranch {
		return apperr.ErrForbidden.WithMessage(
			fmt.Sprintf("push branch %q does not match leased branch %q", req.Resource, lease.ExpectedBranch),
		)
	}
	if len(req.ChangedFiles) == 0 {
		return apperr.ErrForbidden.WithMessage("push has no changed files to check against write_scope")
	}
	return ValidateChangedFiles(req.ChangedFiles, lease.AllowedWriteScope)
}

// ValidateChangedFiles ensures every modified path stays within at least one declared write_scope
// pattern. An empty write_scope allows no files.
func ValidateChangedFiles(changedFiles, writeScope []string) error {
	for _, filePath := range changedFiles {
		cleanPath := strings.TrimPrefix(path.Clean(filePath), "./")
		if !matchesAnyScope(cleanPath, writeScope) {
			return apperr.ErrForbidden.WithMessage(
				fmt.Sprintf("file %q is outside task write_scope %v", cleanPath, writeScope),
			)
		}
	}
	return nil
}

func matchesAnyScope(filePath string, scopes []string) bool {
	for _, rawScope := range scopes {
		scope := strings.TrimPrefix(strings.TrimSpace(rawScope), "./")
		if scope == "" {
			continue
		}
		// Support recursive directory globs like "internal/billing/**".
		if strings.HasSuffix(scope, "/**") {
			prefix := strings.TrimSuffix(scope, "/**")
			if filePath == prefix || strings.HasPrefix(filePath, prefix+"/") {
				return true
			}
			continue
		}
		if matched, err := path.Match(scope, filePath); err == nil && matched {
			return true
		}
	}
	return false
}
