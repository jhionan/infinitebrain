// Package orchestrator implements the Software Factory workflow state machine
// and defines the Orchestrator seam (backed by Postgres + River by default).
package orchestrator

import (
	"fmt"
	"slices"

	"github.com/rian/infinite_brain/pkg/apperr"
)

// Track identifies the execution ceremony level for an Initiative.
type Track string

// Supported execution tracks.
const (
	TrackFactory Track = "factory"
	TrackFast    Track = "fast"
)

// InitiativeStatus represents the workflow stage of an Initiative.
type InitiativeStatus string

// Supported initiative workflow states.
const (
	StatusIntake                 InitiativeStatus = "intake"
	StatusSpecDrafting           InitiativeStatus = "spec_drafting"
	StatusAwaitingSpecReview     InitiativeStatus = "awaiting_spec_review"
	StatusPlanning               InitiativeStatus = "planning"
	StatusAwaitingPlanReview     InitiativeStatus = "awaiting_plan_review"
	StatusExecuting              InitiativeStatus = "executing"
	StatusVerifying              InitiativeStatus = "verifying"
	StatusAwaitingEvidenceReview InitiativeStatus = "awaiting_evidence_review"
	StatusIntegrating            InitiativeStatus = "integrating"
	StatusDone                   InitiativeStatus = "done"
	StatusPaused                 InitiativeStatus = "paused"
	StatusCancelled              InitiativeStatus = "cancelled"
)

// ReviewGate identifies which human/automated approval gate a review satisfies.
type ReviewGate string

// Supported review gates.
const (
	GateSpec       ReviewGate = "spec"
	GateDesign     ReviewGate = "design"
	GatePlan       ReviewGate = "plan"
	GateEvidence   ReviewGate = "evidence"
	GateCodeReview ReviewGate = "code_review"
)

// ReviewDecision is the outcome recorded at a gate.
type ReviewDecision string

// Supported review decisions.
const (
	DecisionApproved         ReviewDecision = "approved"
	DecisionChangesRequested ReviewDecision = "changes_requested"
)

// RejectionTarget identifies which stage a rejected gate must loop back to.
type RejectionTarget string

// Supported stage-aware rejection targets.
const (
	TargetSpec           RejectionTarget = "spec"
	TargetDesign         RejectionTarget = "design"
	TargetPlan           RejectionTarget = "plan"
	TargetImplementation RejectionTarget = "implementation"
)

// TransitionParams describes a candidate state transition.
type TransitionParams struct {
	Track Track
	From  InitiativeStatus
	To    InitiativeStatus
}

// ResumeParams describes a request to take a paused initiative back to To.
// PausedFrom is the status it held when it was paused (initiatives.paused_from_status).
type ResumeParams struct {
	Track      Track
	PausedFrom InitiativeStatus
	To         InitiativeStatus
}

// ReviewRoutingParams describes a review decision to route to the next stage.
type ReviewRoutingParams struct {
	Track           Track
	CurrentStatus   InitiativeStatus
	Gate            ReviewGate
	Decision        ReviewDecision
	RejectionTarget RejectionTarget
	// PriorApprovals lists gates already approved for the same plan revision. Gate 2 needs
	// both design and plan. Approvals of superseded revisions must not be included.
	PriorApprovals []ReviewGate
}

var factoryTransitions = map[InitiativeStatus]map[InitiativeStatus]bool{
	StatusIntake: {
		StatusSpecDrafting: true,
		StatusPaused:       true,
		StatusCancelled:    true,
	},
	StatusSpecDrafting: {
		StatusAwaitingSpecReview: true,
		StatusPaused:             true,
		StatusCancelled:          true,
	},
	StatusAwaitingSpecReview: {
		StatusPlanning:     true,
		StatusSpecDrafting: true,
		StatusPaused:       true,
		StatusCancelled:    true,
	},
	StatusPlanning: {
		StatusAwaitingPlanReview: true,
		StatusPaused:             true,
		StatusCancelled:          true,
	},
	StatusAwaitingPlanReview: {
		StatusExecuting:    true,
		StatusPlanning:     true,
		StatusSpecDrafting: true,
		StatusPaused:       true,
		StatusCancelled:    true,
	},
	StatusExecuting: {
		StatusVerifying: true,
		StatusPaused:    true,
		StatusCancelled: true,
	},
	StatusVerifying: {
		StatusAwaitingEvidenceReview: true,
		StatusExecuting:              true,
		StatusPaused:                 true,
		StatusCancelled:              true,
	},
	StatusAwaitingEvidenceReview: {
		StatusIntegrating:  true,
		StatusExecuting:    true,
		StatusPlanning:     true,
		StatusSpecDrafting: true,
		StatusPaused:       true,
		StatusCancelled:    true,
	},
	StatusIntegrating: {
		StatusDone:      true,
		StatusExecuting: true,
		StatusPaused:    true,
		StatusCancelled: true,
	},
	StatusPaused: {
		StatusCancelled: true, // Every other way out of a pause goes through CanResume.
	},
}

var fastTransitions = map[InitiativeStatus]map[InitiativeStatus]bool{
	StatusIntake: {
		StatusExecuting: true,
		StatusPaused:    true,
		StatusCancelled: true,
	},
	StatusExecuting: {
		StatusVerifying: true,
		StatusPaused:    true,
		StatusCancelled: true,
	},
	StatusVerifying: {
		StatusAwaitingEvidenceReview: true,
		StatusExecuting:              true,
		StatusDone:                   true,
		StatusPaused:                 true,
		StatusCancelled:              true,
	},
	StatusAwaitingEvidenceReview: {
		StatusDone:      true,
		StatusExecuting: true,
		StatusPaused:    true,
		StatusCancelled: true,
	},
	StatusPaused: {
		StatusCancelled: true, // Every other way out of a pause goes through CanResume.
	},
}

// factoryStages and fastStages list, in order, the stages an initiative can be paused in.
var factoryStages = []InitiativeStatus{
	StatusIntake,
	StatusSpecDrafting,
	StatusAwaitingSpecReview,
	StatusPlanning,
	StatusAwaitingPlanReview,
	StatusExecuting,
	StatusVerifying,
	StatusAwaitingEvidenceReview,
	StatusIntegrating,
}

var fastStages = []InitiativeStatus{
	StatusIntake,
	StatusExecuting,
	StatusVerifying,
	StatusAwaitingEvidenceReview,
}

// rewindStages are the stages a paused initiative may be sent back to when humans want work
// redone. Review stages are absent: their gate has to be reached again by redoing the work.
var rewindStages = []InitiativeStatus{
	StatusSpecDrafting,
	StatusPlanning,
	StatusExecuting,
	StatusVerifying,
}

// gateRules ties each gate to the status that waits for it and to the stages its reviewer
// may send the work back to.
var gateRules = map[ReviewGate]gateRule{
	GateSpec: {
		waitingStatus:    StatusAwaitingSpecReview,
		rejectionTargets: []RejectionTarget{TargetSpec},
	},
	GateDesign: {
		waitingStatus:    StatusAwaitingPlanReview,
		rejectionTargets: []RejectionTarget{TargetSpec, TargetDesign, TargetPlan},
	},
	GatePlan: {
		waitingStatus:    StatusAwaitingPlanReview,
		rejectionTargets: []RejectionTarget{TargetSpec, TargetDesign, TargetPlan},
	},
	GateEvidence: {
		waitingStatus:    StatusAwaitingEvidenceReview,
		rejectionTargets: []RejectionTarget{TargetSpec, TargetDesign, TargetPlan, TargetImplementation},
	},
	GateCodeReview: {
		waitingStatus:    StatusVerifying,
		rejectionTargets: []RejectionTarget{TargetImplementation},
	},
}

type gateRule struct {
	waitingStatus    InitiativeStatus
	rejectionTargets []RejectionTarget
}

// CanTransition reports whether moving an initiative from From to To is legal on Track.
func CanTransition(params TransitionParams) bool {
	var table map[InitiativeStatus]map[InitiativeStatus]bool
	switch params.Track {
	case TrackFactory:
		table = factoryTransitions
	case TrackFast:
		table = fastTransitions
	default:
		return false
	}
	return table[params.From][params.To]
}

func stagesFor(track Track) []InitiativeStatus {
	switch track {
	case TrackFactory:
		return factoryStages
	case TrackFast:
		return fastStages
	default:
		return nil
	}
}

// CanResume reports whether a paused initiative may go back to To: either the stage it was
// paused in, or an earlier work stage. It never moves past a gate that was still pending.
func CanResume(params ResumeParams) bool {
	stages := stagesFor(params.Track)
	pausedAt := slices.Index(stages, params.PausedFrom)
	resumeAt := slices.Index(stages, params.To)
	if pausedAt < 0 || resumeAt < 0 {
		return false
	}
	return resumeAt == pausedAt || (resumeAt < pausedAt && slices.Contains(rewindStages, params.To))
}

// NextStatusForReview resolves the InitiativeStatus that follows a gate decision, enforcing
// stage-aware rejection routing. The decision must be for the gate the initiative is waiting on.
// It returns CurrentStatus unchanged when Gate 2 still needs its other approval.
func NextStatusForReview(params *ReviewRoutingParams) (InitiativeStatus, error) {
	rule, ok := gateRules[params.Gate]
	if !ok {
		return "", apperr.ErrValidation.WithMessage(fmt.Sprintf("unsupported review gate %q", params.Gate))
	}
	// The first Gate 2 approval stays in place, so CanTransition alone cannot validate its track.
	if !slices.Contains(stagesFor(params.Track), rule.waitingStatus) {
		return "", apperr.ErrPreconditionFailed.WithMessage(
			fmt.Sprintf("gate %q is unavailable on track %q", params.Gate, params.Track),
		)
	}
	if params.CurrentStatus != rule.waitingStatus {
		return "", apperr.ErrPreconditionFailed.WithMessage(
			fmt.Sprintf("gate %q is decided in %q, but initiative is %q", params.Gate, rule.waitingStatus, params.CurrentStatus),
		)
	}

	var next InitiativeStatus
	var err error
	switch params.Decision {
	case DecisionApproved:
		next = nextStatusOnApproval(params)
	case DecisionChangesRequested:
		next, err = nextStatusOnRejection(params, rule.rejectionTargets)
	default:
		err = apperr.ErrValidation.WithMessage(fmt.Sprintf("unsupported review decision %q", params.Decision))
	}
	if err != nil {
		return "", err
	}

	if next != params.CurrentStatus && !CanTransition(TransitionParams{Track: params.Track, From: params.CurrentStatus, To: next}) {
		return "", apperr.ErrPreconditionFailed.WithMessage(
			fmt.Sprintf("gate %q cannot move initiative from %q to %q on track %q", params.Gate, params.CurrentStatus, next, params.Track),
		)
	}
	return next, nil
}

// nextStatusOnApproval expects a gate already validated against gateRules.
func nextStatusOnApproval(params *ReviewRoutingParams) InitiativeStatus {
	switch params.Gate {
	case GateSpec:
		return StatusPlanning
	case GateDesign:
		return nextStatusOnGate2Approval(params, GatePlan)
	case GatePlan:
		return nextStatusOnGate2Approval(params, GateDesign)
	case GateEvidence:
		if params.Track == TrackFast {
			return StatusDone
		}
		return StatusIntegrating
	case GateCodeReview:
		return StatusAwaitingEvidenceReview
	}
	return params.CurrentStatus
}

// nextStatusOnGate2Approval starts execution only once the other half of Gate 2 is approved too.
func nextStatusOnGate2Approval(params *ReviewRoutingParams, otherGate ReviewGate) InitiativeStatus {
	if slices.Contains(params.PriorApprovals, otherGate) {
		return StatusExecuting
	}
	return params.CurrentStatus
}

func nextStatusOnRejection(params *ReviewRoutingParams, allowed []RejectionTarget) (InitiativeStatus, error) {
	if !slices.Contains(allowed, params.RejectionTarget) {
		return "", apperr.ErrValidation.WithMessage(
			fmt.Sprintf("rejecting gate %q requires a rejection_target in %v, got %q", params.Gate, allowed, params.RejectionTarget),
		)
	}

	switch params.RejectionTarget {
	case TargetSpec:
		return StatusSpecDrafting, nil
	case TargetDesign, TargetPlan:
		return StatusPlanning, nil
	case TargetImplementation:
		return StatusExecuting, nil
	}
	return "", apperr.ErrValidation.WithMessage(fmt.Sprintf("unsupported rejection_target %q", params.RejectionTarget))
}
