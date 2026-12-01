# Runbook — dead-lettered `document.ingested` events

**Covers:** KL-21 / KL-20. A claim event exhausted the worker's redelivery
budget (`push_max_delivery_attempts`, default 5) and was forwarded to
`document.ingested-dlq`.
**Owner:** on-call engineer. **Alert:** P5.4 (not wired yet — until then this is
found by a claim stuck at `EXCEPTION` with no launch row, or a support report).

## 1. Signal

Pub/Sub moved a message to the dead-letter topic. The claim did **not** complete
and may have no `workflow_launches` row.

Not every dead letter is the same failure:

| `last_error` / worker log | Meaning | Action |
|---|---|---|
| `launch investigation: …` | Investigation persistence or launch failed after retries | §3 replay |
| `PUSH_TRANSIENT` repeatedly | A dependency stayed down longer than the retry budget | §3 replay |
| corrupt-blob / integrity | The stored artifact is not what the pipeline expected | **Do not replay.** Escalate to the owner; re-upload is a product decision |
| tenant mismatch / auth | Security-relevant | **Do not replay.** Escalate immediately |

## 2. Inspect (non-destructive)

```bash
# Peek without acknowledging. --auto-ack=false is mandatory: an accidental ack
# is an accidental delete of the only copy outside the 7-day retention window.
gcloud pubsub subscriptions pull document.ingested-dlq-pull \
  --project "$PROJECT" --limit 10 --auto-ack=false --format json
```

For each candidate, record: `event_id`, `tenant_id`, `claim_id`, publish time,
`delivery_attempt`. Do not copy document contents.

Then scope the claim (read-only):

```sql
SELECT id, status, updated_at
  FROM claims
 WHERE id = $1;

SELECT document_id, status, error_code, updated_at
  FROM documents
 WHERE claim_id = $1;

SELECT investigation_id, workflow_id, execution_name, created_at
  FROM workflow_launches
 WHERE claim_id = $1;
```

Interpretation:

- **no `workflow_launches` row, claim at `EXCEPTION`** → the failure is before or
  during launch. Replay is the intended recovery.
- **launch row present** → do not replay yet. The investigation may already be
  running. Check the workflow execution first; a second replay is still
  deduplicated by `EnsureLaunched`, but a duplicate execution wastes model spend.
- **document already `PROCESSED`** → the event was handled; replaying is a no-op
  (idempotent) but unnecessary. Ack it.

## 3. Replay (controlled, one message at a time)

Replay means: republish the original bytes to the source topic, wait for the
worker to converge, verify, then ack the DLQ copy. Never edit the payload.

```bash
# 1. Capture the message body and attributes to a file you control.
gcloud pubsub subscriptions pull document.ingested-dlq-pull \
  --project "$PROJECT" --limit 1 --auto-ack=false --format json > /tmp/dlq-one.json

# 2. Republish the exact data (base64 as received) with the original attributes.
#    The attributes carry tenant_id/event_id; dropping them routes the event to
#    the wrong tenant or breaks idempotency.
gcloud pubsub topics publish document.ingested \
  --project "$PROJECT" \
  --message "$(jq -r '.[0].message.data' /tmp/dlq-one.json | base64 -d)" \
  --attribute event_id="$(jq -r '.[0].message.attributes.event_id' /tmp/dlq-one.json)" \
  --attribute tenant_id="$(jq -r '.[0].message.attributes.tenant_id' /tmp/dlq-one.json)" \
  --attribute event_type="$(jq -r '.[0].message.attributes.event_type // "document.ingested"' /tmp/dlq-one.json)"

# 3. Verify BEFORE acking (see §4). Only then:
gcloud pubsub subscriptions ack document.ingested-dlq-pull \
  --project "$PROJECT" --ack-ids "$(jq -r '.[0].ackId' /tmp/dlq-one.json)"
```

If verification fails, **do not ack** — the message redelivers after the ack
deadline (10 minutes) and stays the operator's problem rather than becoming a
silent loss.

## 4. Verify recovery

```sql
-- exactly one launch row for the claim (idempotent dedupe)
SELECT count(*) FROM workflow_launches WHERE claim_id = $1;

-- the investigation the launch points at
SELECT id, status, created_at FROM investigations WHERE claim_id = $1;
```

- Launch row count **1**, investigation present, workflow execution visible in
  the provider console → recovery complete; ack the DLQ message.
- Launch row count **0** after replay → the pipeline failed again. Read
  `worker.push.terminal` / `worker.push.transient` logs for the same `event_id`
  and escalate with that evidence. Do not loop replays indefinitely.
- Launch row count **>1** → stop and escalate; this is a dedupe defect, not an
  operator error.

## 5. Never do

- `--auto-ack` on a blind pull (deletes the only copy).
- Delete or shorten the `document.ingested-dlq-pull` subscription or its
  retention during an incident.
- `UPDATE`/`INSERT` claim, document, investigation, or launch rows by hand.
- Bulk-replay every message in the DLQ. Scope is per `claim_id`/`event_id`.
- Replay a tenant-mismatch or integrity-failure message without the owner.

## 6. What is proven, and what is not

| Claim | Evidence |
|---|---|
| The DLQ topic has a durable subscriber with a never-expire policy and 7-day retention | `scripts/ci/check_dlq_subscription.py` (pre-commit + CI); `infra/terraform/pubsub.tf` |
| A message can be pulled, inspected with attributes intact, and acked without redelivery | `TestEmulatorDLQSubscriptionPullAck` (emulator-services, required by name) |
| A poison message actually **lands** in the DLQ after `max_delivery_attempts` | **Not proven.** The Pub/Sub emulator does not implement `dead_letter_policy`. First real proof is a staging poison event in P6. |
| Operator IAM is least-privilege | `var.dlq_operator_members` (empty by default): subscriber on the DLQ subscription, publisher on the source topic only |
