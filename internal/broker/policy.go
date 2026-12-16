package broker

import (
	"fmt"
	"path"
	"strings"

	"github.com/rian/infinite_brain/pkg/apperr"
)

// TaskLeaseSnapshot represents the active authoritative lease state checked before any brokered action.
type TaskLeaseSnapshot struct {
	ActiveFencingToken int64
	AllowedCaps        []Capability
	AllowedWriteScope  []string
	ExpectedBranch     string
}

// AuthorizeRequest checks fencing token, capability allowlist, branch prefix, and write_scope boundaries.
func AuthorizeRequest(req *ExecutionRequest, lease *TaskLeaseSnapshot) error {
	if req.FencingToken != lease.ActiveFencingToken {
		return apperr.ErrPreconditionFailed.WithMessage(
			fmt.Sprintf("stale fencing token: got %d, active is %d", req.FencingToken, lease.ActiveFencingToken),
		)
	}

	if !hasCapability(lease.AllowedCaps, req.Capability) {
		return apperr.ErrForbidden.WithMessage(
			fmt.Sprintf("agent is not permitted to invoke capability %q", req.Capability),
		)
	}

	if req.Capability == CapGitPushBranch {
		if lease.ExpectedBranch != "" && req.Resource != lease.ExpectedBranch {
			return apperr.ErrForbidden.WithMessage(
				fmt.Sprintf("push branch %q does not match leased branch %q", req.Resource, lease.ExpectedBranch),
			)
		}
		if err := ValidateChangedFiles(req.ChangedFiles, lease.AllowedWriteScope); err != nil {
			return err
		}
	}

	return nil
}

// ValidateChangedFiles ensures every modified path stays within at least one declared write_scope pattern.
func ValidateChangedFiles(changedFiles, writeScope []string) error {
	if len(writeScope) == 0 {
		return nil
	}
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

func hasCapability(allowed []Capability, target Capability) bool {
	for _, capItem := range allowed {
		if capItem == target {
			return true
		}
	}
	return false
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
