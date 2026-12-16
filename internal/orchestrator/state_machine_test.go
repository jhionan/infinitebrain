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
			name: "done is terminal",
			params: orchestrator.TransitionParams{
				Track: orchestrator.TrackFactory,
				From:  orchestrator.StatusDone,
				To:    orchestrator.StatusExecuting,
			},
			want: false,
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
			name: "gate 2 approved unlocks executing",
			params: orchestrator.ReviewRoutingParams{
				Track:         orchestrator.TrackFactory,
				CurrentStatus: orchestrator.StatusAwaitingPlanReview,
				Gate:          orchestrator.GatePlan,
				Decision:      orchestrator.DecisionApproved,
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
