package orchestrator_test

import (
	"errors"
	"testing"

	"github.com/rian/infinite_brain/internal/orchestrator"
	"github.com/rian/infinite_brain/pkg/apperr"
)

func TestCanTransition_FactoryAndFastTracks(t *testing.T) {
	tests := []struct {
		name   string
		params orchestrator.TransitionParams
		want   bool
	}{
		{
			name: "factory intake to spec drafting",
			params: orchestrator.TransitionParams{
				Track: orchestrator.TrackFactory,
				From:  orchestrator.StatusIntake,
				To:    orchestrator.StatusSpecDrafting,
			},
			want: true,
		},
		{
			name: "factory cannot skip directly from intake to executing",
			params: orchestrator.TransitionParams{
				Track: orchestrator.TrackFactory,
				From:  orchestrator.StatusIntake,
				To:    orchestrator.StatusExecuting,
			},
			want: false,
		},
		{
			name: "fast track moves directly from intake to executing",
			params: orchestrator.TransitionParams{
				Track: orchestrator.TrackFast,
				From:  orchestrator.StatusIntake,
				To:    orchestrator.StatusExecuting,
			},
			want: true,
		},
		{
			name: "fast track starts verification after executing",
			params: orchestrator.TransitionParams{
				Track: orchestrator.TrackFast, From: orchestrator.StatusExecuting, To: orchestrator.StatusVerifying,
			},
			want: true,
		},
		{
			name: "fast track cannot skip verification",
			params: orchestrator.TransitionParams{
				Track: orchestrator.TrackFast, From: orchestrator.StatusExecuting, To: orchestrator.StatusDone,
			},
			want: false,
		},
		{
			name: "fast track can complete after verification without a human evidence gate",
			params: orchestrator.TransitionParams{
				Track: orchestrator.TrackFast, From: orchestrator.StatusVerifying, To: orchestrator.StatusDone,
			},
			want: true,
		},
		{
			name: "done is terminal",
			params: orchestrator.TransitionParams{
				Track: orchestrator.TrackFactory,
				From:  orchestrator.StatusDone,
				To:    orchestrator.StatusExecuting,
			},
			want: false,
		},
		{
			name: "factory pause cannot be left through a plain transition",
			params: orchestrator.TransitionParams{
				Track: orchestrator.TrackFactory,
				From:  orchestrator.StatusPaused,
				To:    orchestrator.StatusExecuting,
			},
			want: false,
		},
		{
			name: "fast pause cannot be left through a plain transition",
			params: orchestrator.TransitionParams{
				Track: orchestrator.TrackFast,
				From:  orchestrator.StatusPaused,
				To:    orchestrator.StatusVerifying,
			},
			want: false,
		},
		{
			name: "paused initiative can be cancelled",
			params: orchestrator.TransitionParams{
				Track: orchestrator.TrackFactory,
				From:  orchestrator.StatusPaused,
				To:    orchestrator.StatusCancelled,
			},
			want: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := orchestrator.CanTransition(tt.params); got != tt.want {
				t.Errorf("CanTransition(%+v) = %v, want %v", tt.params, got, tt.want)
			}
		})
	}
}

func TestNextStatusForReview_StageAwareRouting(t *testing.T) {
	tests := []struct {
		name    string
		params  orchestrator.ReviewRoutingParams
		want    orchestrator.InitiativeStatus
		wantErr error
	}{
		{
			name: "gate 1 approved moves to planning",
			params: orchestrator.ReviewRoutingParams{
				Track:         orchestrator.TrackFactory,
				CurrentStatus: orchestrator.StatusAwaitingSpecReview,
				Gate:          orchestrator.GateSpec,
				Decision:      orchestrator.DecisionApproved,
			},
			want: orchestrator.StatusPlanning,
		},
		{
			name: "gate 2 plan approval after design approval unlocks executing",
			params: orchestrator.ReviewRoutingParams{
				Track:          orchestrator.TrackFactory,
				CurrentStatus:  orchestrator.StatusAwaitingPlanReview,
				Gate:           orchestrator.GatePlan,
				Decision:       orchestrator.DecisionApproved,
				PriorApprovals: []orchestrator.ReviewGate{orchestrator.GateDesign},
			},
			want: orchestrator.StatusExecuting,
		},
		{
			name: "gate 2 design approval after plan approval unlocks executing",
			params: orchestrator.ReviewRoutingParams{
				Track:          orchestrator.TrackFactory,
				CurrentStatus:  orchestrator.StatusAwaitingPlanReview,
				Gate:           orchestrator.GateDesign,
				Decision:       orchestrator.DecisionApproved,
				PriorApprovals: []orchestrator.ReviewGate{orchestrator.GatePlan},
			},
			want: orchestrator.StatusExecuting,
		},
		{
			name: "gate 2 design approval alone keeps waiting for the plan",
			params: orchestrator.ReviewRoutingParams{
				Track:         orchestrator.TrackFactory,
				CurrentStatus: orchestrator.StatusAwaitingPlanReview,
				Gate:          orchestrator.GateDesign,
				Decision:      orchestrator.DecisionApproved,
			},
			want: orchestrator.StatusAwaitingPlanReview,
		},
		{
			name: "gate 2 plan approved twice still waits for the design",
			params: orchestrator.ReviewRoutingParams{
				Track:          orchestrator.TrackFactory,
				CurrentStatus:  orchestrator.StatusAwaitingPlanReview,
				Gate:           orchestrator.GatePlan,
				Decision:       orchestrator.DecisionApproved,
				PriorApprovals: []orchestrator.ReviewGate{orchestrator.GatePlan},
			},
			want: orchestrator.StatusAwaitingPlanReview,
		},
		{
			name: "gate 2 plan rejected for requirements routes back to spec drafting",
			params: orchestrator.ReviewRoutingParams{
				Track:           orchestrator.TrackFactory,
				CurrentStatus:   orchestrator.StatusAwaitingPlanReview,
				Gate:            orchestrator.GatePlan,
				Decision:        orchestrator.DecisionChangesRequested,
				RejectionTarget: orchestrator.TargetSpec,
			},
			want: orchestrator.StatusSpecDrafting,
		},
		{
			name: "code review rejected routes verifying back to executing",
			params: orchestrator.ReviewRoutingParams{
				Track:           orchestrator.TrackFactory,
				CurrentStatus:   orchestrator.StatusVerifying,
				Gate:            orchestrator.GateCodeReview,
				Decision:        orchestrator.DecisionChangesRequested,
				RejectionTarget: orchestrator.TargetImplementation,
			},
			want: orchestrator.StatusExecuting,
		},
		{
			name: "gate 3 approved moves factory to integrating",
			params: orchestrator.ReviewRoutingParams{
				Track:         orchestrator.TrackFactory,
				CurrentStatus: orchestrator.StatusAwaitingEvidenceReview,
				Gate:          orchestrator.GateEvidence,
				Decision:      orchestrator.DecisionApproved,
			},
			want: orchestrator.StatusIntegrating,
		},
		{
			name: "gate 3 approved moves fast track straight to done",
			params: orchestrator.ReviewRoutingParams{
				Track:         orchestrator.TrackFast,
				CurrentStatus: orchestrator.StatusAwaitingEvidenceReview,
				Gate:          orchestrator.GateEvidence,
				Decision:      orchestrator.DecisionApproved,
			},
			want: orchestrator.StatusDone,
		},
		{
			name: "gate 3 rejected for implementation routes to executing",
			params: orchestrator.ReviewRoutingParams{
				Track:           orchestrator.TrackFactory,
				CurrentStatus:   orchestrator.StatusAwaitingEvidenceReview,
				Gate:            orchestrator.GateEvidence,
				Decision:        orchestrator.DecisionChangesRequested,
				RejectionTarget: orchestrator.TargetImplementation,
			},
			want: orchestrator.StatusExecuting,
		},
		{
			name: "gate 3 rejected for design routes back to planning",
			params: orchestrator.ReviewRoutingParams{
				Track:           orchestrator.TrackFactory,
				CurrentStatus:   orchestrator.StatusAwaitingEvidenceReview,
				Gate:            orchestrator.GateEvidence,
				Decision:        orchestrator.DecisionChangesRequested,
				RejectionTarget: orchestrator.TargetDesign,
			},
			want: orchestrator.StatusPlanning,
		},
		{
			name: "gate 3 rejected for misunderstood requirement routes back to spec drafting",
			params: orchestrator.ReviewRoutingParams{
				Track:           orchestrator.TrackFactory,
				CurrentStatus:   orchestrator.StatusAwaitingEvidenceReview,
				Gate:            orchestrator.GateEvidence,
				Decision:        orchestrator.DecisionChangesRequested,
				RejectionTarget: orchestrator.TargetSpec,
			},
			want: orchestrator.StatusSpecDrafting,
		},
		{
			name: "rejection without target fails validation",
			params: orchestrator.ReviewRoutingParams{
				Track:         orchestrator.TrackFactory,
				CurrentStatus: orchestrator.StatusAwaitingEvidenceReview,
				Gate:          orchestrator.GateEvidence,
				Decision:      orchestrator.DecisionChangesRequested,
			},
			wantErr: apperr.ErrValidation,
		},
		{
			name: "approving spec while executing fails precondition",
			params: orchestrator.ReviewRoutingParams{
				Track:         orchestrator.TrackFactory,
				CurrentStatus: orchestrator.StatusExecuting,
				Gate:          orchestrator.GateSpec,
				Decision:      orchestrator.DecisionApproved,
			},
			wantErr: apperr.ErrPreconditionFailed,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := orchestrator.NextStatusForReview(&tt.params)
			if tt.wantErr != nil {
				if !errors.Is(err, tt.wantErr) {
					t.Fatalf("err = %v, want %v", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != tt.want {
				t.Errorf("NextStatusForReview() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestNextStatusForReview_RejectionNeverAdvances(t *testing.T) {
	tests := []struct {
		name   string
		status orchestrator.InitiativeStatus
		gate   orchestrator.ReviewGate
		target orchestrator.RejectionTarget
	}{
		{"plan rejected for implementation", orchestrator.StatusAwaitingPlanReview, orchestrator.GatePlan, orchestrator.TargetImplementation},
		{"design rejected for implementation", orchestrator.StatusAwaitingPlanReview, orchestrator.GateDesign, orchestrator.TargetImplementation},
		{"spec rejected for plan", orchestrator.StatusAwaitingSpecReview, orchestrator.GateSpec, orchestrator.TargetPlan},
		{"spec rejected for design", orchestrator.StatusAwaitingSpecReview, orchestrator.GateSpec, orchestrator.TargetDesign},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := orchestrator.NextStatusForReview(&orchestrator.ReviewRoutingParams{
				Track:           orchestrator.TrackFactory,
				CurrentStatus:   tt.status,
				Gate:            tt.gate,
				Decision:        orchestrator.DecisionChangesRequested,
				RejectionTarget: tt.target,
			})
			if !errors.Is(err, apperr.ErrValidation) {
				t.Fatalf("got (%q, %v), want ErrValidation", got, err)
			}
		})
	}
}

func TestNextStatusForReview_GateMustBeTheOneWaiting(t *testing.T) {
	bothGate2 := []orchestrator.ReviewGate{orchestrator.GateDesign, orchestrator.GatePlan}
	tests := []struct {
		name   string
		params orchestrator.ReviewRoutingParams
	}{
		{"first design approval on fast track", orchestrator.ReviewRoutingParams{
			Track: orchestrator.TrackFast, CurrentStatus: orchestrator.StatusAwaitingPlanReview,
			Gate: orchestrator.GateDesign, Decision: orchestrator.DecisionApproved,
		}},
		{"first plan approval on unknown track", orchestrator.ReviewRoutingParams{
			Track: "unknown", CurrentStatus: orchestrator.StatusAwaitingPlanReview,
			Gate: orchestrator.GatePlan, Decision: orchestrator.DecisionApproved,
		}},
		{"fast evidence approved while executing", orchestrator.ReviewRoutingParams{
			Track: orchestrator.TrackFast, CurrentStatus: orchestrator.StatusExecuting,
			Gate: orchestrator.GateEvidence, Decision: orchestrator.DecisionApproved,
		}},
		{"late plan approval during evidence review", orchestrator.ReviewRoutingParams{
			Track: orchestrator.TrackFactory, CurrentStatus: orchestrator.StatusAwaitingEvidenceReview,
			Gate: orchestrator.GatePlan, Decision: orchestrator.DecisionApproved, PriorApprovals: bothGate2,
		}},
		{"duplicate spec approval during plan review", orchestrator.ReviewRoutingParams{
			Track: orchestrator.TrackFactory, CurrentStatus: orchestrator.StatusAwaitingPlanReview,
			Gate: orchestrator.GateSpec, Decision: orchestrator.DecisionApproved,
		}},
		{"plan approved while paused", orchestrator.ReviewRoutingParams{
			Track: orchestrator.TrackFactory, CurrentStatus: orchestrator.StatusPaused,
			Gate: orchestrator.GatePlan, Decision: orchestrator.DecisionApproved, PriorApprovals: bothGate2,
		}},
		{"stale plan rejection during evidence review", orchestrator.ReviewRoutingParams{
			Track: orchestrator.TrackFactory, CurrentStatus: orchestrator.StatusAwaitingEvidenceReview,
			Gate: orchestrator.GatePlan, Decision: orchestrator.DecisionChangesRequested, RejectionTarget: orchestrator.TargetPlan,
		}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := orchestrator.NextStatusForReview(&tt.params)
			if !errors.Is(err, apperr.ErrPreconditionFailed) {
				t.Fatalf("got (%q, %v), want ErrPreconditionFailed", got, err)
			}
		})
	}
}

func TestCanResume_ReturnsToPausedStageOrEarlierWork(t *testing.T) {
	const (
		factory = orchestrator.TrackFactory
		fast    = orchestrator.TrackFast
	)
	tests := []struct {
		name   string
		params orchestrator.ResumeParams
		want   bool
	}{
		{"back to intake", orchestrator.ResumeParams{Track: factory, PausedFrom: orchestrator.StatusIntake, To: orchestrator.StatusIntake}, true},
		{"back to evidence review", orchestrator.ResumeParams{Track: factory, PausedFrom: orchestrator.StatusAwaitingEvidenceReview, To: orchestrator.StatusAwaitingEvidenceReview}, true},
		{"back to integrating", orchestrator.ResumeParams{Track: factory, PausedFrom: orchestrator.StatusIntegrating, To: orchestrator.StatusIntegrating}, true},
		{"re-plan from executing", orchestrator.ResumeParams{Track: factory, PausedFrom: orchestrator.StatusExecuting, To: orchestrator.StatusPlanning}, true},
		{"redo execution after retries ran out", orchestrator.ResumeParams{Track: fast, PausedFrom: orchestrator.StatusVerifying, To: orchestrator.StatusExecuting}, true},
		{"intake cannot skip to executing", orchestrator.ResumeParams{Track: factory, PausedFrom: orchestrator.StatusIntake, To: orchestrator.StatusExecuting}, false},
		{"spec review cannot skip to planning", orchestrator.ResumeParams{Track: factory, PausedFrom: orchestrator.StatusAwaitingSpecReview, To: orchestrator.StatusPlanning}, false},
		{"plan review cannot skip to executing", orchestrator.ResumeParams{Track: factory, PausedFrom: orchestrator.StatusAwaitingPlanReview, To: orchestrator.StatusExecuting}, false},
		{"cannot rewind onto an already decided gate", orchestrator.ResumeParams{Track: factory, PausedFrom: orchestrator.StatusExecuting, To: orchestrator.StatusAwaitingPlanReview}, false},
		{"fast track has no planning stage", orchestrator.ResumeParams{Track: fast, PausedFrom: orchestrator.StatusExecuting, To: orchestrator.StatusPlanning}, false},
		{"unknown paused status", orchestrator.ResumeParams{Track: factory, To: orchestrator.StatusExecuting}, false},
		{"done cannot be resumed", orchestrator.ResumeParams{Track: factory, PausedFrom: orchestrator.StatusDone, To: orchestrator.StatusDone}, false},
		{"unknown track", orchestrator.ResumeParams{PausedFrom: orchestrator.StatusExecuting, To: orchestrator.StatusExecuting}, false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := orchestrator.CanResume(tt.params); got != tt.want {
				t.Errorf("CanResume(%+v) = %v, want %v", tt.params, got, tt.want)
			}
		})
	}
}
