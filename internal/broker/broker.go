// Package broker implements Infinite Brain's secretless agent Capability Broker.
// Coding agents never receive raw credentials; they invoke scoped capabilities
// server-side while SecretStore resolves or mints short-lived credentials internally.
package broker

import (
	"context"
	"time"

	"github.com/google/uuid"
)

// Capability identifies an authorized server-side action an agent can invoke.
type Capability string

// Core brokered capabilities.
const (
	CapGitPushBranch      Capability = "git.push_branch"
	CapGitHubOpenPR       Capability = "github.open_pr"
	CapEvidencePresignPut Capability = "evidence.presign_put"
	CapQARunSuite         Capability = "qa.run_suite"
)

// SecretRef points to a secret stored in AWS Secrets Manager/KMS, OpenBao, or dev env.
type SecretRef struct {
	Namespace string
	Key       string
}

// DynamicCredRequest requests a short-lived, task-scoped credential (e.g., staging DB role).
type DynamicCredRequest struct {
	Role   string
	TaskID uuid.UUID
	TTL    time.Duration
}

// DynamicCredential holds an ephemeral credential lease managed by SecretStore.
type DynamicCredential struct {
	LeaseID   string
	Username  string
	Secret    string
	ExpiresAt time.Time
}

// SecretStore abstracts secret retrieval and dynamic credential minting.
// Implementations: AWSSecretsStore (default in prod), EnvSecretStore (local dev), OpenBaoSecretStore (optional).
type SecretStore interface {
	GetSecret(ctx context.Context, ref SecretRef) ([]byte, error)
	MintDynamicCredential(ctx context.Context, req DynamicCredRequest) (*DynamicCredential, error)
	RevokeCredential(ctx context.Context, leaseID string) error
}

// ExecutionRequest describes a brokered capability call made by an agent.
type ExecutionRequest struct {
	ProjectID    uuid.UUID
	TaskID       uuid.UUID
	AgentID      uuid.UUID
	FencingToken int64
	Capability   Capability
	// Resource is the leased source branch for both pushes and PRs.
	Resource string
	// ChangedFiles must be computed server-side from the pushed diff, never copied from the
	// agent's own report: the write_scope check is only as trustworthy as this list.
	ChangedFiles []string
	Payload      map[string]string
}

// ExecutionResult contains only sanitized, credential-free output returned to the agent.
type ExecutionResult struct {
	Outcome  string
	Metadata map[string]string
}

// CapabilityBroker authorizes, executes, scrubs, and audits agent operations.
type CapabilityBroker interface {
	Execute(ctx context.Context, req *ExecutionRequest) (*ExecutionResult, error)
}
