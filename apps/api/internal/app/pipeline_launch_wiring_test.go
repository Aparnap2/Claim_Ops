package app

// KL-19 production wiring contracts. These are construction-level tests: no
// database call is made, so they run in the unit gate. The end-to-end proof
// that a qualifying claim persists one investigation and starts exactly one
// execution lives in lifecycle_e2e_test.go, whose processor is now built by
// BuildProductionProcessor (the same call both entrypoints make).

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"claimops-api/internal/invest"
	"claimops-api/internal/investigate"
	"claimops-api/internal/workflow"

	"github.com/jackc/pgx/v5/pgxpool"
)

// stubWorkflowProvider satisfies workflow.WorkflowProvider without any I/O.
type stubWorkflowProvider struct {
	starts int
}

var _ workflow.WorkflowProvider = (*stubWorkflowProvider)(nil)

func (s *stubWorkflowProvider) StartExecution(_ context.Context, _ string, _ any) (string, error) {
	s.starts++
	return "", nil
}

func (s *stubWorkflowProvider) GetExecution(_ context.Context, _ string) (string, json.RawMessage, error) {
	return "", nil, workflow.ErrExecutionNotFound
}

func (s *stubWorkflowProvider) SendCallback(context.Context, string, any) error { return nil }

func (s *stubWorkflowProvider) DeployWorkflow(context.Context, string, string) error { return nil }

func (s *stubWorkflowProvider) ExecutionResourceName(workflowID, executionID string) string {
	return "projects/p/locations/l/workflows/" + workflowID + "/executions/" + executionID
}

// stubLauncher satisfies worker.InvestigationLauncher.
type stubLauncher struct {
	calls int
}

func (s *stubLauncher) EnsureLaunched(context.Context, string, string, string, invest.UnresolvedException, string, investigate.ExpireAuth) (string, bool, error) {
	s.calls++
	return "exec-stub", true, nil
}

// lazyPool builds a pool without connecting to Postgres (pgxpool connects on
// first acquire, and construction never acquires).
func lazyPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	pool, err := pgxpool.New(context.Background(),
		"postgres://claimops:claimops@127.0.0.1:1/claimops?sslmode=disable&connect_timeout=1")
	if err != nil {
		t.Fatalf("lazy pool: %v", err)
	}
	t.Cleanup(pool.Close)
	return pool
}

// TestBuildProductionProcessorFailsClosedWithoutLauncher is the KL-19
// regression: a production construction with no launch dependency must fail
// at boot, never run with a silently disabled launch edge.
func TestBuildProductionProcessorFailsClosedWithoutLauncher(t *testing.T) {
	fp, err := BuildProductionProcessor(ProcessorDeps{})
	if fp != nil {
		t.Fatalf("processor = %+v, want nil on unconfigured launcher", fp)
	}
	if !errors.Is(err, ErrLauncherUnconfigured) {
		t.Fatalf("err = %v, want ErrLauncherUnconfigured", err)
	}
}

// A provider without the pool needed for the durable launch stores is also a
// configuration error, not a degraded build.
func TestBuildProductionProcessorRejectsProviderWithoutPool(t *testing.T) {
	_, err := BuildProductionProcessor(ProcessorDeps{Workflows: &stubWorkflowProvider{}})
	if !errors.Is(err, ErrLauncherUnconfigured) {
		t.Fatalf("err = %v, want ErrLauncherUnconfigured", err)
	}
}

// TestBuildProductionProcessorWiresLauncher is the positive construction
// contract: supplying the provider is enough; the constructor builds the PG
// envelope/launch stores and arms the processor.
func TestBuildProductionProcessorWiresLauncher(t *testing.T) {
	provider := &stubWorkflowProvider{}
	fp, err := BuildProductionProcessor(ProcessorDeps{
		Pool:       lazyPool(t),
		Workflows:  provider,
		WorkflowID: "claim-investigation-test",
	})
	if err != nil {
		t.Fatalf("BuildProductionProcessor: %v", err)
	}
	if fp.Processor == nil {
		t.Fatal("Processor is nil")
	}
	if fp.Processor.Launcher == nil {
		t.Fatal("Processor.Launcher is nil: provider did not arm the launch edge")
	}
	if fp.Processor.WorkflowID != "claim-investigation-test" {
		t.Fatalf("WorkflowID = %q, want claim-investigation-test", fp.Processor.WorkflowID)
	}
	l, ok := fp.Processor.Launcher.(*investigate.Launcher)
	if !ok {
		t.Fatalf("Launcher = %T, want *investigate.Launcher", fp.Processor.Launcher)
	}
	if l.Envelopes == nil || l.Workflows == nil || l.Launches == nil {
		t.Fatalf("launcher deps incomplete: envelopes=%v workflows=%v launches=%v",
			l.Envelopes == nil, l.Workflows == nil, l.Launches == nil)
	}
	if l.Workflows != workflow.WorkflowProvider(provider) {
		t.Fatalf("launcher provider = %T, want the supplied provider", l.Workflows)
	}
}

// TestBuildFullProcessorHonorsExplicitLauncher preserves the test injection
// seam: an explicitly supplied launcher wins and is not replaced.
func TestBuildFullProcessorHonorsExplicitLauncher(t *testing.T) {
	fake := &stubLauncher{}
	fp, err := BuildFullProcessor(ProcessorDeps{
		Pool:     lazyPool(t),
		Launcher: fake,
		// A provider is present to prove the explicit launcher wins.
		Workflows: &stubWorkflowProvider{},
	})
	if err != nil {
		t.Fatalf("BuildFullProcessor: %v", err)
	}
	if fp.Processor.Launcher != fake {
		t.Fatalf("Launcher = %T, want the explicitly supplied fake", fp.Processor.Launcher)
	}
}

// TestBuildFullProcessorAllowsLaunchDisabled documents the intentionally
// permissive test/regression path used by tests that exercise a processor
// with no launch edge. Production callers use BuildProductionProcessor.
func TestBuildFullProcessorAllowsLaunchDisabled(t *testing.T) {
	fp, err := BuildFullProcessor(ProcessorDeps{})
	if err != nil {
		t.Fatalf("BuildFullProcessor: %v", err)
	}
	if fp.Processor.Launcher != nil {
		t.Fatalf("Launcher = %T, want nil for a launch-disabled construction", fp.Processor.Launcher)
	}
}
