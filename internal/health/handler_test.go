package health_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	ibv1 "github.com/rian/infinite_brain/api/gen/ib/v1"
	"github.com/rian/infinite_brain/internal/health"
)

type stubProbe struct {
	err error
}

func (s stubProbe) Ping(_ context.Context) error { return s.err }

func TestHealthHandler_Check_ReportsHealthyAndDegraded(t *testing.T) {
	t.Run("all healthy", func(t *testing.T) {
		h := health.NewHandler(health.HandlerParams{
			Version: "v2.0.0",
			Probes:  []health.NamedProbe{{Name: "postgres", Probe: stubProbe{}}},
		})
		resp, err := h.Check(context.Background(), &ibv1.CheckRequest{})
		if err != nil {
			t.Fatalf("Check() error: %v", err)
		}
		if resp.GetStatus() != "ok" {
			t.Errorf("status = %q, want ok", resp.GetStatus())
		}
	})

	t.Run("dependency unhealthy", func(t *testing.T) {
		h := health.NewHandler(health.HandlerParams{
			Version: "v2.0.0",
			Probes:  []health.NamedProbe{{Name: "postgres", Probe: stubProbe{err: errors.New("connection refused")}}},
		})
		resp, err := h.Check(context.Background(), &ibv1.CheckRequest{})
		if err != nil {
			t.Fatalf("Check() error: %v", err)
		}
		if resp.GetStatus() != "degraded" {
			t.Errorf("status = %q, want degraded", resp.GetStatus())
		}
	})
}

func TestHealthHandler_Ready_HTTPStatusCodes(t *testing.T) {
	tests := []struct {
		name     string
		probeErr error
		wantCode int
	}{
		{"ready", nil, http.StatusOK},
		{"not ready", errors.New("down"), http.StatusServiceUnavailable},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := health.NewHandler(health.HandlerParams{
				Version: "dev",
				Probes:  []health.NamedProbe{{Name: "postgres", Probe: stubProbe{err: tt.probeErr}}},
			})
			rec := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodGet, "/health/ready", http.NoBody)
			h.Ready(rec, req)
			if rec.Code != tt.wantCode {
				t.Errorf("HTTP status = %d, want %d", rec.Code, tt.wantCode)
			}
		})
	}
}
