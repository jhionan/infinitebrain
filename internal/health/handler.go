// Package health provides Connect-Go and HTTP liveness/readiness probes.
package health

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"google.golang.org/protobuf/types/known/timestamppb"

	ibv1 "github.com/rian/infinite_brain/api/gen/ib/v1"
)

// Probe checks the health of a single runtime dependency (e.g., PostgreSQL).
type Probe interface {
	Ping(ctx context.Context) error
}

// NamedProbe pairs a dependency name with its Probe.
type NamedProbe struct {
	Name  string
	Probe Probe
}

// Handler serves both Connect RPC HealthService and Kubernetes HTTP probes.
type Handler struct {
	version string
	probes  []NamedProbe
}

// HandlerParams configures a health Handler.
type HandlerParams struct {
	Version string
	Probes  []NamedProbe
}

// NewHandler constructs a health Handler.
func NewHandler(params HandlerParams) *Handler {
	return &Handler{
		version: params.Version,
		probes:  params.Probes,
	}
}

// Check implements ibv1connect.HealthServiceHandler (Connect RPC + REST GET /api/v1/health via Vanguard).
func (h *Handler) Check(ctx context.Context, _ *ibv1.CheckRequest) (*ibv1.CheckResponse, error) {
	deps, allHealthy := h.evaluateProbes(ctx)
	status := "ok"
	if !allHealthy {
		status = "degraded"
	}

	return &ibv1.CheckResponse{
		Status:       status,
		Version:      h.version,
		CheckedAt:    timestamppb.New(time.Now().UTC()),
		Dependencies: deps,
	}, nil
}

// Live handles GET /health/live (always 200 while the process is running).
func (h *Handler) Live(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{
		"status":  "ok",
		"version": h.version,
	})
}

// Ready handles GET /health/ready (200 when all probes succeed, 503 otherwise).
func (h *Handler) Ready(w http.ResponseWriter, r *http.Request) {
	deps, allHealthy := h.evaluateProbes(r.Context())
	code := http.StatusOK
	status := "ready"
	if !allHealthy {
		code = http.StatusServiceUnavailable
		status = "not_ready"
	}

	writeJSON(w, code, map[string]any{
		"status":       status,
		"version":      h.version,
		"dependencies": deps,
	})
}

func (h *Handler) evaluateProbes(ctx context.Context) ([]*ibv1.DependencyCheck, bool) {
	probeCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()

	allHealthy := true
	results := make([]*ibv1.DependencyCheck, 0, len(h.probes))
	for _, named := range h.probes {
		err := named.Probe.Ping(probeCtx)
		check := &ibv1.DependencyCheck{
			Name:    named.Name,
			Healthy: err == nil,
		}
		if err != nil {
			allHealthy = false
			check.Detail = err.Error()
		}
		results = append(results, check)
	}
	return results, allHealthy
}

func writeJSON(w http.ResponseWriter, statusCode int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(statusCode)
	_ = json.NewEncoder(w).Encode(body)
}
