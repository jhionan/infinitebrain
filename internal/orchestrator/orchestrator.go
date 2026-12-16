package orchestrator

import (
	"context"

	"github.com/google/uuid"
)

// StartInitiativeParams carries inputs to begin orchestrating an Initiative.
type StartInitiativeParams struct {
	InitiativeID uuid.UUID
	Track        Track
	ActorUserID  *uuid.UUID
}

// ReviewDecisionParams carries inputs recorded when a human or automated reviewer decides a gate.
type ReviewDecisionParams struct {
	InitiativeID    uuid.UUID
	Gate            ReviewGate
	Decision        ReviewDecision
	RejectionTarget RejectionTarget
	Summary         string
	ReviewerUserID  *uuid.UUID
	ReviewerAgentID *uuid.UUID
	SpecRevisionID  *uuid.UUID
	PlanRevisionID  *uuid.UUID
	SubmissionID    *uuid.UUID
}

// TaskResultParams carries inputs submitted when an agent completes a leased task attempt.
type TaskResultParams struct {
	TaskID       uuid.UUID
	LeaseID      uuid.UUID
	FencingToken int64
	AgentID      uuid.UUID
	BranchName   string
	CommitSHA    string
	ChangedFiles []string
	Summary      string
	TokenInput   int64
	TokenOutput  int64
}

// LeaseExpiredParams identifies a task lease whose heartbeat expired.
type LeaseExpiredParams struct {
	LeaseID      uuid.UUID
	TaskID       uuid.UUID
	FencingToken int64
}

// Orchestrator is the workflow boundary for the Software Factory.
// Default implementation uses the PostgreSQL state machine + River transactional jobs;
// alternative engines (e.g., Temporal) can implement this same contract without changing callers.
type Orchestrator interface {
	StartInitiative(ctx context.Context, params StartInitiativeParams) error
	SubmitReviewDecision(ctx context.Context, params *ReviewDecisionParams) (InitiativeStatus, error)
	SubmitTaskResult(ctx context.Context, params *TaskResultParams) error
	HandleLeaseExpired(ctx context.Context, params LeaseExpiredParams) error
}
