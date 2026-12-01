// Package config loads service configuration from the environment.
// Fail-fast: invalid values are rejected at startup, never mid-request.
package config

import (
	"fmt"
	"os"
	"strconv"
	"strings"
)

// Config holds the runtime configuration for the Go API edge.
type Config struct {
	Port        string
	AppEnv      string
	OtelEnabled bool

	// GCP/transport settings (same code local + prod; only values change).
	GCPProject           string
	PubSubTopicDocuments string
	PubSubSubDocuments   string
	GCSBucketDocuments   string
	OutboxPollMS         int
	WorkerDatabaseURL    string
	DatabaseURL          string
	PolicyBaseURL        string

	// Worker binary (cmd/worker) push settings.
	WorkerPort         string
	PushAuthMode       string
	PushAudience       string
	PushServiceAccount string

	// GCW workflow emulator and downstream service URLs.
	WorkflowsEmulatorHost string
	WorkflowsProject      string
	WorkflowsLocation     string
	AgentURL              string
	APIURL                string

	// HITL webhook authentication (APA-9). Empty fails closed at request
	// time (WEBHOOK_MISCONFIGURED) — never bypassed by APP_ENV.
	HITLWebhookSecret string
}

// Load reads configuration from the environment with safe defaults.
func Load() (Config, error) {
	cfg := Config{
		Port:                  envOr("PORT", "8000"),
		AppEnv:                envOr("APP_ENV", "local"),
		GCPProject:            envOr("GCP_PROJECT", "local-dev"),
		PubSubTopicDocuments:  envOr("PUBSUB_TOPIC_DOCUMENTS", "document.ingested"),
		PubSubSubDocuments:    envOr("PUBSUB_SUBSCRIPTION_DOCUMENTS", "document.ingested-worker"),
		GCSBucketDocuments:    envOr("GCS_BUCKET_DOCUMENTS", "claimops-documents-local"),
		WorkerDatabaseURL:     envOr("WORKER_DATABASE_URL", "postgres://claimops_worker:claimops_worker@localhost:5433/claimops"),
		DatabaseURL:           envOr("DATABASE_URL", os.Getenv("TEST_POSTGRES_DSN")),
		PolicyBaseURL:         envOr("POLICY_BASE_URL", "http://localhost:3001"),
		WorkerPort:            envOr("WORKER_PORT", "8081"),
		PushAuthMode:          envOr("PUSH_AUTH_MODE", "none"),
		PushAudience:          os.Getenv("PUSH_AUDIENCE"),
		PushServiceAccount:    os.Getenv("PUSH_SERVICE_ACCOUNT"),
		WorkflowsEmulatorHost: envOr("WORKFLOWS_EMULATOR_HOST", ""),
		WorkflowsProject:      envOr("WORKFLOWS_PROJECT", "my-project"),
		WorkflowsLocation:     envOr("WORKFLOWS_LOCATION", "us-central1"),
		AgentURL:              envOr("AGENT_URL", "http://localhost:8081"),
		APIURL:                envOr("API_URL", "http://localhost:8000"),
		HITLWebhookSecret:     os.Getenv("HITL_WEBHOOK_SECRET"),
	}
	pollRaw := envOr("OUTBOX_POLL_MS", "1000")
	poll, err := strconv.Atoi(pollRaw)
	if err != nil || poll <= 0 {
		return Config{}, fmt.Errorf("invalid OUTBOX_POLL_MS %q: must be a positive integer", pollRaw)
	}
	cfg.OutboxPollMS = poll
	otelRaw := envOr("OTEL_ENABLED", "false")
	enabled, err := strconv.ParseBool(otelRaw)
	if err != nil {
		return Config{}, fmt.Errorf("invalid OTEL_ENABLED %q: %w", otelRaw, err)
	}
	cfg.OtelEnabled = enabled
	if cfg.Port == "" {
		return Config{}, fmt.Errorf("PORT must not be empty")
	}
	if cfg.GCPProject == "" {
		return Config{}, fmt.Errorf("GCP_PROJECT must not be empty")
	}
	// KL-19: the worker's investigation launch edge is not optional in
	// production. An empty host used to select a provider pointing at
	// localhost, which fails every launch at runtime; require the endpoint
	// explicitly rather than booting a processor that cannot launch.
	if host := strings.TrimSpace(cfg.WorkflowsEmulatorHost); host == "" {
		if cfg.AppEnv == "prod" {
			return Config{}, fmt.Errorf("WORKFLOWS_EMULATOR_HOST must be set with APP_ENV=prod: the investigation launcher cannot be unconfigured")
		}
	} else if strings.Contains(host, "://") &&
		!strings.HasPrefix(host, "http://") && !strings.HasPrefix(host, "https://") {
		return Config{}, fmt.Errorf("invalid WORKFLOWS_EMULATOR_HOST %q: only http:// or https:// endpoints are supported", host)
	}
	switch cfg.PushAuthMode {
	case "none":
		if cfg.AppEnv == "prod" {
			return Config{}, fmt.Errorf("PUSH_AUTH_MODE=none is rejected with APP_ENV=prod")
		}
	case "oidc":
		if cfg.PushAudience == "" || cfg.PushServiceAccount == "" {
			return Config{}, fmt.Errorf("PUSH_AUTH_MODE=oidc requires PUSH_AUDIENCE and PUSH_SERVICE_ACCOUNT")
		}
	default:
		return Config{}, fmt.Errorf("invalid PUSH_AUTH_MODE %q: must be none or oidc", cfg.PushAuthMode)
	}
	return cfg, nil
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
