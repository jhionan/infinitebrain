// Package orchestrator implements the Software Factory workflow state machine
// and defines the Orchestrator seam (backed by Postgres + River by default).
package orchestrator

import (
	"fmt"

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

// ReviewRoutingParams describes a review decision to route to the next stage.
type ReviewRoutingParams struct {
	Track           Track
	CurrentStatus   InitiativeStatus
	Gate            ReviewGate
	Decision        ReviewDecision
	RejectionTarget RejectionTarget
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
		StatusSpecDrafting: true,
		StatusPlanning:     true,
		StatusExecuting:    true,
		StatusVerifying:    true,
		StatusCancelled:    true,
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
		StatusDone:      true,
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
		StatusExecuting: true,
		StatusVerifying: true,
		StatusCancelled: true,
	},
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

// NextStatusForReview resolves the exact next InitiativeStatus for a gate decision,
// enforcing stage-aware rejection routing.
func NextStatusForReview(params *ReviewRoutingParams) (InitiativeStatus, error) {
	if params.Decision == DecisionApproved {
		return nextStatusOnApproval(params)
	}
	if params.Decision == DecisionChangesRequested {
		return nextStatusOnRejection(params)
	}
	return "", apperr.ErrValidation.WithMessage(fmt.Sprintf("unsupported review decision %q", params.Decision))
}

func nextStatusOnApproval(params *ReviewRoutingParams) (InitiativeStatus, error) {
	var next InitiativeStatus
	switch params.Gate {
	case GateSpec:
		next = StatusPlanning
	case GateDesign, GatePlan:
		next = StatusExecuting
	case GateEvidence:
		if params.Track == TrackFast {
			next = StatusDone
		} else {
			next = StatusIntegrating
		}
	case GateCodeReview:
		next = StatusAwaitingEvidenceReview
	default:
		return "", apperr.ErrValidation.WithMessage(fmt.Sprintf("unsupported review gate %q", params.Gate))
	}

	if !CanTransition(TransitionParams{Track: params.Track, From: params.CurrentStatus, To: next}) {
		return "", apperr.ErrPreconditionFailed.WithMessage(
			fmt.Sprintf("cannot approve gate %q while initiative is %q on track %q", params.Gate, params.CurrentStatus, params.Track),
		)
	}
	return next, nil
}

func nextStatusOnRejection(params *ReviewRoutingParams) (InitiativeStatus, error) {
	var next InitiativeStatus
	switch params.RejectionTarget {
	case TargetSpec:
		next = StatusSpecDrafting
	case TargetDesign, TargetPlan:
		next = StatusPlanning
	case TargetImplementation:
		next = StatusExecuting
	default:
		return "", apperr.ErrValidation.WithMessage("changes_requested requires a valid rejection_target")
	}

	if !CanTransition(TransitionParams{Track: params.Track, From: params.CurrentStatus, To: next}) {
		return "", apperr.ErrPreconditionFailed.WithMessage(
			fmt.Sprintf("cannot route rejection target %q from %q on track %q", params.RejectionTarget, params.CurrentStatus, params.Track),
		)
	}
	return next, nil
}
