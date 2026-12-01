// Command api boots the ClaimOps Go Fiber edge service with its
// document-transport plane: GCS-backed ingest, transactional outbox,
// Pub/Sub publish via the outbox dispatcher, and a pull worker loop.
//
// Degradation is explicit and loud, never silent: without a database DSN
// the API still serves (uploads fail closed); without the worker DSN or
// Pub/Sub reachability the dispatcher/pull loops stay off while ingestion
// keeps recording outbox rows for a later worker-enabled instance.
package main

import (
	"context"
	"fmt"
	"log"
	"time"

	"claimops-api/internal/adapters/gcsblob"
	"claimops-api/internal/adapters/pubsubadapter"
	workeradapter "claimops-api/internal/adapters/worker"
	"claimops-api/internal/app"
	"claimops-api/internal/config"
	"claimops-api/internal/handlers"
	"claimops-api/internal/ingest"
	"claimops-api/internal/observability"
	"claimops-api/internal/outbox"
	"claimops-api/internal/repository/postgres"
	"claimops-api/internal/workflow"

	"cloud.google.com/go/pubsub"
	"cloud.google.com/go/storage"
	"github.com/jackc/pgx/v5/pgxpool"
)

// outboxPublishTimeout bounds a single outbox publish attempt. The dispatcher
// loop is given the server-lifetime context, so without this bound one dead
// Pub/Sub would block the whole loop inside the client's retry path instead of
// degrading to a transient failure (APA-44). It is per attempt, not per batch.
const outboxPublishTimeout = 30 * time.Second

func main() {
	cfg, err := config.Load()
	if err != nil {
		log.Fatalf("config: %v", err)
	}
	shutdown := observability.Init("claimops-api", cfg.OtelEnabled)
	defer shutdown()

	ctx := context.Background()
	var uploader handlers.Uploader = app.PendingUploader{}
	if cfg.DatabaseURL != "" {
		if svc, err := buildIngestService(ctx, cfg); err != nil {
			log.Printf("ingest: degraded (%v); document uploads will fail closed", err)
		} else {
			uploader = svc
			startTransportPlane(ctx, cfg, svc)
		}
	} else {
		log.Print("ingest: no DATABASE_URL; document uploads will fail closed")
	}

	// HITL decision pool (authoritative Claims.Transition) — shares DATABASE_URL.
	var decisionPool *pgxpool.Pool
	if cfg.DatabaseURL != "" {
		if p, err := pgxpool.New(ctx, cfg.DatabaseURL); err == nil {
			decisionPool = p
			defer p.Close()
		} else {
			log.Printf("decision: pool unavailable (%v); HITL decision will fail closed", err)
		}
	}
	fiberApp := app.NewWithDeps(uploader, decisionPool)
	if decisionPool != nil {
		// APA-9: HMAC secret is mandatory fail-closed at request time.
		// An empty secret keeps boot alive but every decision request
		// rejects with WEBHOOK_MISCONFIGURED; the secret value itself is
		// never logged.
		secret := cfg.HITLWebhookSecret
		if secret == "" {
			log.Print("decision: HITL_WEBHOOK_SECRET empty; decision endpoint will fail closed")
		}
		fiberApp.Post("/v1/claims/:id/decision", handlers.DecisionHandler(decisionPool, secret))
		log.Print("api: HITL decision endpoint enabled at POST /v1/claims/:id/decision (HMAC enforced)")
	}
	addr := fmt.Sprintf(":%s", cfg.Port)
	log.Printf("claimops-api listening on %s (env=%s)", addr, cfg.AppEnv)
	if err := fiberApp.Listen(addr); err != nil {
		log.Fatalf("listen: %v", err)
	}
}

// compile-time check: *ingest.Service satisfies the handler contract.
var _ handlers.Uploader = (*ingest.Service)(nil)

// buildIngestService wires the GCS-backed transactional ingest path.
func buildIngestService(ctx context.Context, cfg config.Config) (*ingest.Service, error) {
	pool, err := pgxpool.New(ctx, cfg.DatabaseURL)
	if err != nil {
		return nil, fmt.Errorf("api pool: %w", err)
	}
	sclient, err := storage.NewClient(ctx)
	if err != nil {
		pool.Close()
		return nil, fmt.Errorf("storage client: %w", err)
	}
	return ingest.NewService(gcsblob.New(cfg.GCSBucketDocuments, sclient), pool), nil
}

// startTransportPlane launches the outbox dispatcher and the Pub/Sub pull
// worker loop as background goroutines. Failures here degrade to
// serving-only mode: outbox rows accumulate for a later worker.
func startTransportPlane(ctx context.Context, cfg config.Config, svc *ingest.Service) {
	wpool, err := pgxpool.New(ctx, cfg.WorkerDatabaseURL)
	if err != nil {
		log.Printf("transport: worker pool unavailable (%v); dispatcher and pull loop disabled", err)
		return
	}
	pclient, err := pubsub.NewClient(ctx, cfg.GCPProject)
	if err != nil {
		wpool.Close()
		log.Printf("transport: pubsub client unavailable (%v); dispatcher and pull loop disabled", err)
		return
	}
	if err := ensureTopicSubscription(ctx, pclient, cfg); err != nil {
		wpool.Close()
		_ = pclient.Close()
		log.Printf("transport: pubsub topology unavailable (%v); dispatcher and pull loop disabled", err)
		return
	}
	publisher := pubsubadapter.NewPublisher(pclient, cfg.PubSubTopicDocuments)
	disp := outbox.New(
		workeradapter.NewOutboxStore(wpool),
		func(ctx context.Context, e postgres.OutboxEvent) error {
			_, err := publisher.PublishEvent(ctx, e.EventType, e.Payload, map[string]string{
				"event_id":  e.EventID,
				"tenant_id": string(e.Tenant),
			})
			return err
		},
		10, 5, 5*time.Second, outboxPublishTimeout,
	)
	go runDispatcher(ctx, disp, cfg.OutboxPollMS)

	full, err := app.BuildProductionProcessor(app.ProcessorDeps{
		Blobs:         svc.Blobs,
		Pool:          svc.Pool,
		PolicyBaseURL: cfg.PolicyBaseURL,
		WebhookSecret: cfg.HITLWebhookSecret,
		// KL-19: arm the persist-then-launch edge. The launcher is
		// constructed inside BuildProductionProcessor over the real PG
		// stores; only the provider is supplied here.
		Workflows: workflow.NewGCWProvider(
			cfg.WorkflowsEmulatorHost, cfg.WorkflowsProject, cfg.WorkflowsLocation),
	})
	if err != nil {
		wpool.Close()
		_ = pclient.Close()
		log.Fatalf("transport: full processor: %v", err)
	}
	sub := pubsubadapter.NewSubscriber(pclient, cfg.PubSubSubDocuments)
	handle := app.DocumentEventHandler(full.Processor)
	// APA-30 (Option A): propagate TRANSIENT as Nack so failed work
	// redelivers; TERMINAL/SUCCESS/DUPLICATE stay Ack via the handler's
	// classification, keeping poison messages from spinning.
	pull := app.PullCallback(handle)
	go func() {
		err := sub.ReceiveEvent(ctx, pull)
		if err != nil {
			log.Printf("transport: pull loop ended: %v", err)
		}
	}()
	log.Print("transport: dispatcher and pull worker running")
}

// ensureTopicSubscription creates the topic and pull subscription when
// missing (idempotent; works on the emulator and on real GCP with
// pubsub.topics.create / pubsub.subscriptions.create). Terraform owns
// production topology long-term; this keeps local/dev boot self-sufficient.
func ensureTopicSubscription(ctx context.Context, client *pubsub.Client, cfg config.Config) error {
	topic := client.Topic(cfg.PubSubTopicDocuments)
	exists, err := topic.Exists(ctx)
	if err != nil {
		return fmt.Errorf("topic check: %w", err)
	}
	if !exists {
		if _, err := client.CreateTopic(ctx, cfg.PubSubTopicDocuments); err != nil {
			return fmt.Errorf("create topic: %w", err)
		}
	}
	sub := client.Subscription(cfg.PubSubSubDocuments)
	exists, err = sub.Exists(ctx)
	if err != nil {
		return fmt.Errorf("subscription check: %w", err)
	}
	if !exists {
		_, err := client.CreateSubscription(ctx, cfg.PubSubSubDocuments, pubsub.SubscriptionConfig{
			Topic:       topic,
			AckDeadline: 60 * time.Second,
		})
		if err != nil {
			return fmt.Errorf("create subscription: %w", err)
		}
	}
	return nil
}

// runDispatcher polls the outbox until ctx ends (server lifetime scope).
func runDispatcher(ctx context.Context, disp *outbox.Dispatcher, pollMS int) {
	t := time.NewTicker(time.Duration(pollMS) * time.Millisecond)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			published, dead, err := disp.RunOnce(ctx)
			if err != nil {
				log.Printf("transport: dispatcher error: %v", err)
				continue
			}
			if published+dead > 0 {
				log.Printf("transport: dispatcher published=%d dead=%d", published, dead)
			}
		}
	}
}
