package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	connect "connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connecthttp"

	ibv1 "github.com/rian/infinite_brain/api/gen/ib/v1"
	"github.com/rian/infinite_brain/api/gen/ib/v1/ibv1connect"
	"github.com/rian/infinite_brain/internal/health"
)

type okProbe struct{}

func (okProbe) Ping(_ context.Context) error { return nil }

func TestServer_VanguardServesRESTAndConnectFromOneProtobufContract(t *testing.T) {
	handler, err := buildHandler(handlerParams{
		Version: "v2-test",
		Probes:  []health.NamedProbe{{Name: "postgres", Probe: okProbe{}}},
	})
	if err != nil {
		t.Fatalf("buildHandler: %v", err)
	}

	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)

	// 1. Verify auto-mapped REST route via Vanguard (google.api.http GET /api/v1/health).
	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, srv.URL+"/api/v1/health", http.NoBody)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatalf("GET /api/v1/health: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/v1/health status = %d, want 200", resp.StatusCode)
	}
	var payload map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		t.Fatalf("decode REST response: %v", err)
	}
	if payload["status"] != "ok" {
		t.Errorf("REST status = %v, want ok", payload["status"])
	}

	// 2. Verify native Connect v2 RPC on the exact same handler.
	transport := connecthttp.NewTransport(srv.Client(), srv.URL)
	client := ibv1connect.NewHealthServiceClient(connect.NewClient(transport))
	rpcResp, err := client.Check(context.Background(), &ibv1.CheckRequest{})
	if err != nil {
		t.Fatalf("Connect Check: %v", err)
	}
	if rpcResp.GetVersion() != "v2-test" {
		t.Errorf("Connect version = %q, want v2-test", rpcResp.GetVersion())
	}

	// 3. Verify plain Kubernetes liveness probe.
	liveReq, err := http.NewRequestWithContext(context.Background(), http.MethodGet, srv.URL+"/health/live", http.NoBody)
	if err != nil {
		t.Fatalf("new live request: %v", err)
	}
	liveResp, err := srv.Client().Do(liveReq)
	if err != nil {
		t.Fatalf("GET /health/live: %v", err)
	}
	defer func() { _ = liveResp.Body.Close() }()

	if liveResp.StatusCode != http.StatusOK {
		t.Errorf("GET /health/live status = %d, want 200", liveResp.StatusCode)
	}
}
