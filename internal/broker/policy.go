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

func (lease *TaskLeaseSnapshot) matchesIdentity(req *ExecutionRequest) bool {
	return lease != nil && req != nil &&
		lease.ProjectID != uuid.Nil && lease.ProjectID == req.ProjectID &&
		lease.TaskID != uuid.Nil && lease.TaskID == req.TaskID &&
		lease.AgentID != uuid.Nil && lease.AgentID == req.AgentID
}

// AuthorizeRequest checks that req belongs to the caller's own live lease at now, that its
// fencing token is current, and that the capability, branch, and write_scope allow the action.
func AuthorizeRequest(req *ExecutionRequest, lease *TaskLeaseSnapshot, now time.Time) error {
	if !lease.matchesIdentity(req) {
		return apperr.ErrForbidden.WithMessage("project, task and agent must match the lease")
	}
	if lease.Status != LeaseStatusActive || !now.Before(lease.ExpiresAt) {
		return apperr.ErrPreconditionFailed.WithMessage(
			fmt.Sprintf("lease for task %s is no longer active", req.TaskID),
		)
	}
	if req.FencingToken <= 0 || req.FencingToken != lease.ActiveFencingToken {
		return apperr.ErrPreconditionFailed.WithMessage("task lease fencing token is missing or stale")
	}

	if !slices.Contains(lease.AllowedCaps, req.Capability) {
		return apperr.ErrForbidden.WithMessage(
			fmt.Sprintf("agent is not permitted to invoke capability %q", req.Capability),
		)
	}

	if req.Capability == CapGitPushBranch || req.Capability == CapGitHubOpenPR {
		return authorizeBranch(req, lease)
	}
	return nil
}

// authorizeBranch checks the source branch for both operations. Pushes also require a verified diff.
func authorizeBranch(req *ExecutionRequest, lease *TaskLeaseSnapshot) error {
	if strings.TrimSpace(lease.ExpectedBranch) == "" || req.Resource != lease.ExpectedBranch {
		return apperr.ErrForbidden.WithMessage("source branch must match the leased branch")
	}
	if req.Capability == CapGitHubOpenPR {
		return nil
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
		if !matchesAnyScope(filePath, writeScope) {
			return apperr.ErrForbidden.WithMessage(
				fmt.Sprintf("file %q is outside task write_scope %v", filePath, writeScope),
			)
		}
	}
	return nil
}

func matchesAnyScope(filePath string, scopes []string) bool {
	file := repositoryPath(filePath)
	if file == nil {
		return false
	}
	for _, rawScope := range scopes {
		scope := repositoryPath(strings.Trim(rawScope, " \t\n\r\f\v"))
		if matchesScope(file, scope) {
			return true
		}
	}
	return false
}

// Keep normalization in sync with write_scope_prefix in PostgreSQL. Only scope
// patterns are trimmed. Spaces in a filename are significant.
func repositoryPath(raw string) []string {
	if path.IsAbs(raw) || strings.Contains(raw, "\\") || slices.Contains(strings.Split(raw, "/"), "..") {
		return nil
	}
	clean := path.Clean(raw)
	if clean == "." {
		return nil
	}
	return strings.Split(clean, "/")
}

// A whole ** segment consumes zero or more path components. On a mismatch,
// retry the suffix after the most recent ** with one extra component consumed.
func matchesScope(file, scope []string) bool {
	i, j, star, retry := 0, 0, -1, 0
	for i < len(file) {
		if j < len(scope) && scope[j] == "**" {
			star, retry = j, i
			j++
			continue
		}
		if j < len(scope) {
			matched, err := path.Match(scope[j], file[i])
			if err != nil {
				return false
			}
			if matched {
				i++
				j++
				continue
			}
		}
		if star < 0 {
			return false
		}
		retry++
		i, j = retry, star+1
	}
	for j < len(scope) && scope[j] == "**" {
		j++
	}
	return j == len(scope)
}
