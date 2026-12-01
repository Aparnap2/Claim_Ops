package pubsubadapter

// KL-21: the dead-letter topic needs a subscriber, and the operator needs a
// pull/ack path that works. This test proves the second half against the real
// Pub/Sub emulator: a subscription configured the way
// `google_pubsub_subscription.documents_dlq_pull` is (never-expire policy,
// explicit retention, 10-minute ack deadline) accepts a published message,
// returns it with its attributes intact, and stops redelivering once acked.
//
// What this does NOT prove: dead-letter *forwarding*. The Pub/Sub emulator
// does not implement dead_letter_policy, so "a poison message actually lands
// in the DLQ after the redelivery budget" is a P6/staging check (KL-21). The
// structural half is covered by scripts/ci/check_dlq_subscription.py, which
// fails if the Terraform has a dead_letter_topic with no attached,
// never-expiring, retention-bearing subscription.
//
// Skips cleanly when PUBSUB_EMULATOR_HOST is unset or unreachable; the
// emulator-services job requires it by name via check_emulator_gated_tests.py.

import (
	"context"
	"fmt"
	"net"
	"os"
	"testing"
	"time"

	"cloud.google.com/go/pubsub"
)

const dlqTestRetention = 7 * 24 * time.Hour

func TestEmulatorDLQSubscriptionPullAck(t *testing.T) {
	host := os.Getenv("PUBSUB_EMULATOR_HOST")
	if host == "" {
		t.Skip("PUBSUB_EMULATOR_HOST unset: skipping DLQ pull/ack")
	}
	probe, err := net.DialTimeout("tcp", host, 2*time.Second)
	if err != nil {
		t.Skipf("emulator at %q unreachable: %v", host, err)
	}
	probe.Close()

	ctx := context.Background()
	client, err := pubsub.NewClient(ctx, "test-project") // honors PUBSUB_EMULATOR_HOST
	if err != nil {
		t.Fatalf("emulator client: %v", err)
	}
	defer client.Close()

	suffix := time.Now().UnixNano()
	topic, err := client.CreateTopic(ctx, fmt.Sprintf("dlq-topic-%d", suffix))
	if err != nil {
		t.Fatalf("create DLQ topic: %v", err)
	}
	t.Cleanup(func() { _ = topic.Delete(context.Background()) })

	// Mirrors infra/terraform/pubsub.tf documents_dlq_pull.
	sub, err := client.CreateSubscription(ctx, fmt.Sprintf("dlq-pull-%d", suffix), pubsub.SubscriptionConfig{
		Topic:             topic,
		AckDeadline:       10 * time.Minute,
		RetentionDuration: dlqTestRetention,
		// time.Duration(0) means "never expire". Google deletes an idle
		// subscription after 31 days by default; an idle DLQ must survive that.
		// (The field is `optional.Duration`, an interface: assigning a typed
		// zero is how the client expresses an explicit never-expire policy.)
		ExpirationPolicy: time.Duration(0),
		RetryPolicy: &pubsub.RetryPolicy{
			MinimumBackoff: 10 * time.Second,
			MaximumBackoff: 600 * time.Second,
		},
	})
	if err != nil {
		t.Fatalf("create DLQ subscription: %v", err)
	}
	t.Cleanup(func() { _ = sub.Delete(context.Background()) })

	cfg, err := sub.Config(ctx)
	if err != nil {
		t.Fatalf("read subscription config: %v", err)
	}
	ttl, ok := cfg.ExpirationPolicy.(time.Duration)
	if !ok || ttl != 0 {
		t.Fatalf("subscription expiry policy = %#v, want time.Duration(0) (never expire)", cfg.ExpirationPolicy)
	}
	// The service may round the retention; anything within a minute of the
	// intended week is the configured window, not a provider default.
	if d := cfg.RetentionDuration - dlqTestRetention; d < -time.Minute || d > time.Minute {
		t.Fatalf("retention = %v, want %v", cfg.RetentionDuration, dlqTestRetention)
	}

	payload := []byte(`{"event_id":"evt-poison","claim_id":"claim-1"}`)
	attrs := map[string]string{
		"event_id":   "evt-poison",
		"tenant_id":  "tenant-dlq",
		"event_type": "document.ingested",
	}
	res := topic.Publish(ctx, &pubsub.Message{Data: payload, Attributes: attrs})
	if _, err := res.Get(ctx); err != nil {
		t.Fatalf("publish to DLQ topic: %v", err)
	}

	// One Receive loop for both phases. A second concurrent Receive on the
	// same subscription returns immediately with an error, which would make a
	// separate "no redelivery" pull pass vacuously.
	recvCtx, stop := context.WithCancel(context.Background())
	defer stop()
	deliveries := make(chan *pubsub.Message, 4)
	receiveErr := make(chan error, 1)
	go func() {
		receiveErr <- sub.Receive(recvCtx, func(_ context.Context, m *pubsub.Message) {
			select {
			case deliveries <- m:
			default:
				m.Nack()
			}
		})
	}()

	var first *pubsub.Message
	select {
	case first = <-deliveries:
	case err := <-receiveErr:
		t.Fatalf("receive from DLQ subscription: %v", err)
	case <-time.After(20 * time.Second):
		t.Fatal("no message delivered within 20s")
	}

	if string(first.Data) != string(payload) {
		t.Fatalf("payload mismatch: got %q want %q", first.Data, payload)
	}
	for k, want := range attrs {
		if got := first.Attributes[k]; got != want {
			t.Fatalf("attribute %q = %q, want %q (all: %v)", k, got, want, first.Attributes)
		}
	}
	first.Ack()

	// Acknowledged messages must not come back: this is what makes the ack
	// safe for an operator who has already replayed the payload.
	select {
	case m := <-deliveries:
		m.Nack()
		t.Fatalf("message %s redelivered after ack", m.ID)
	case err := <-receiveErr:
		t.Fatalf("receive loop ended early: %v", err)
	case <-time.After(5 * time.Second):
	}
}
