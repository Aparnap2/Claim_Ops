# ClaimOps — P5 Operational Reliability & Observability Qualification

**Status:** Registered, not started. Owner-defined milestone (2026-12-01).
**Baseline measured:** `fix/kl-19-launcher-wiring@296a374` (stacked, unmerged).
**Milestone owner:** engineering. **Exit authority:** owner.

This milestone answers one question:

> Can ClaimOps demonstrate, by fault injection on an exact SHA, that every
> committed unit of work is either completed or recoverable, that every failure
> is classified and visible to an operator, and that the system never reports
> success when durable processing failed?

P5 does not gate the current release decision by itself. It is expected to
produce findings that become release blockers. The baseline measurement already
produced two: KL-21 (the dead-letter topic had no subscriber, so dead letters
were discarded) was fixed before the candidate SHA was frozen; KL-22 (the outbox
retry budget resets on restart) is open and belongs to P5.1.

## 1. Scope

In scope: the critical path

`API → PostgreSQL transaction → outbox → Pub/Sub → worker → investigation persistence → workflow launch`

and the operator surface needed to tell a business exception apart from an
infrastructure failure.

Sub-phases:

| Sub-phase | Deliverable |
|---|---|
| P5.1 | Error taxonomy + retry/ack contract, applied across API, ingest, outbox, worker, launch |
| P5.2 | Structured logging with stable event names, error class, correlation/trace IDs |
| P5.3 | Metrics and distributed tracing over the critical path (OTLP-neutral) |
| P5.4 | Health semantics, critical alerts with owners, runbooks |
| P5.5 | Fault injection and recovery qualification |
| P5.6 | Operational evidence report bound to an exact SHA |

## 2. Non-goals

- **Real GCP** IAM, provider authentication, quotas, managed Pub/Sub/GCS/Workflows behaviour — P6. P5 runs against Mockoon/localgcp unless a sub-phase says otherwise.
- **Capacity/throughput SLOs.** P5.5 proves *bounded* behaviour under injected faults. It does not establish a throughput ceiling; that needs a separate load run.
- **Security depth** (ASVS L2, authorization matrix, threat model) — P4.
- **Vendor APM selection.** P5.3 may name a backend only for the staging deployment; application code stays on OpenTelemetry APIs.
- **UI implementation.** This repository has no UI app (`apps/` contains only `api`). Acceptance criterion 13 is therefore restated in §5 as a queue/state contract the API must expose; any pixel-level evidence belongs to the UI owner.

## 3. Baseline at `296a374` (measured, not assumed)

| Area | Observed | Evidence | Status |
|---|---|---|---|
| Error taxonomy | Only delivery semantics are classified: `SUCCESS`/`DUPLICATE`/`TERMINAL`/`TRANSIENT`. No shared error-class type exists anywhere in the pipeline. | `apps/api/internal/worker/processor.go:266-286`; no `errorClass`-style type outside `internal/investigate/orchestrate/fallback.go:127-129` (LLM-only) | GAP |
| Tracing | `observability.Init` is a stub that logs and returns an empty shutdown. All `go.opentelemetry.io/*` modules are `// indirect`; no `otelhttp`, `otelpgx`, or span is started. | `apps/api/internal/observability/otel.go:1-15`; `apps/api/go.mod:59-66` | GAP |
| Metrics vocabulary | Ten counters. `http_request_duration_seconds` is a **sum**, not a histogram, so p50/p95/p99 are impossible by construction. No outbox backlog/age, worker outcome, launch success/failure, DB pool, or GCS series. | `apps/api/internal/metrics/metrics.go:10-24`, `:265-285` | PARTIAL |
| Metrics exposure | `/metrics` is served unauthenticated and is explicitly in the tenant-skip list. | `apps/api/internal/app/app.go:69-72`; `apps/api/internal/middleware/tenant.go:17` | GAP (needs an exposure decision) |
| Health | One static `{"ok":true}` handler used for every probe. No dependency check, no readiness/liveness split. Cloud Run services declare **no** startup or liveness probe. | `apps/api/internal/handlers/handlers.go:24-26`; `infra/terraform/run.tf` (no `probe` block) | GAP |
| Dead-letter durability | **Fixed during registration (KL-21).** `document.ingested-dlq-pull` is a pull subscription with a never-expire policy and 7-day retention; the structural guard fails if it disappears, and the emulator test proves pull → ack → no redelivery. Dead-letter **forwarding** is still unobserved (the emulator has no `dead_letter_policy`). | `infra/terraform/pubsub.tf`; `scripts/ci/check_dlq_subscription.py`; `dlq_pull_emulator_test.go`; `docs/runbooks/DLQ_REPLAY.md` | PARTIAL — no dead-letter counter or alert; forwarding is P6 |
| Outbox retry budget | `publish_attempts` is persisted by `MarkFailed`, but the poison threshold is decided from an **in-memory** `attempts` map, and `ClaimUnpublished` does not filter on `publish_attempts`. A restart resets the budget; a quarantined row can cycle forever. | `apps/api/internal/outbox/dispatcher.go:62`, `:134-146`; `apps/api/internal/repository/postgres/outbox_repository.go:77-88` | GAP |
| Terminal processing | `OutcomeTerminal` is acknowledged with HTTP 200 and a warning log. No error class, no attempt count, no durable failure record beyond the document status. | `apps/api/internal/app/pushevents.go:87-110` | GAP |
| Alerts | `monitoring.googleapis.com` is enabled; no alert policy, notification channel, or dashboard exists in `infra/`. | `infra/terraform/apis.tf:12`; no `google_monitoring_*` resource | GAP |
| Runbooks | One runbook exists (DLQ inspection and controlled replay). No runbook for outbox backlog, PG outage, GCS outage, launch reconciliation, or tenant-authorization incident. | `docs/runbooks/DLQ_REPLAY.md`; `docs/runbooks/README.md` | PARTIAL |
| Correlation | Correlation and request IDs are attached by middleware and available via `observability.With(ctx)`. Per-event fields are inconsistent: `worker.push.*` logs carry tenant/message_id/error but no claim ID, attempt, or retryability. | `apps/api/internal/middleware/correlation.go:28-32`; `apps/api/internal/app/pushevents.go:97-118` | PARTIAL |

Anything in this table that is not re-measured at the P5 candidate SHA is
unverified for that SHA.

## 4. Acceptance criteria

Each row must be evidenced by a committed test, a gate artifact, or a dated
record — never by a code pointer alone.

| # | Criterion | Evidence | Baseline |
|---|---|---|---|
| 1 | Error taxonomy implemented across API, ingestion, outbox, worker and workflow launch | type + table test asserting every classified error maps to a retry decision | GAP |
| 2 | Retries bounded, jittered, and persisted where recovery requires it | test proving the budget survives process restart and that exhaustion is terminal | GAP |
| 3 | Ack/Nack verified for transaction and crash windows | lifecycle + fault-injection tests (extend `internal/app/lifecycle_e2e_test.go`) | PARTIAL (P2.1 windows covered; dependency outages not) |
| 4 | DLQ or durable terminal failure handling implemented **and tested** | subscription/retention in `pubsub.tf` (done) + a counter/alert and a staging poison event proving forwarding | PARTIAL — KL-21 durable surface proven; forwarding + alert still open |
| 5 | Structured logs include correlation IDs and error classification | assertion over emitted JSON for each lifecycle event | GAP |
| 6 | Metrics cover API, outbox, messaging, worker, workflow, DB, GCS | `/metrics` fixture containing the named series, including a latency **histogram** | PARTIAL |
| 7 | Distributed trace spans claim submission → workflow launch | trace assertion against a local collector (one trace ID, named spans per hop) | GAP |
| 8 | Liveness, readiness and startup semantics implemented | separate endpoints + Cloud Run probes; test that liveness survives a DB outage and readiness fails | GAP |
| 9 | Critical alerts have thresholds, owners and runbooks | alert definitions in `infra/` + `docs/runbooks/*` with owner and escalation | GAP — one runbook exists, zero alerts |
| 10 | Fault-injection tests demonstrate recovery from dependency outages | PG down, Pub/Sub down, GCS down, each restored; no lost committed work | PARTIAL — a real Pub/Sub-down case exists (`internal/app/infra_matrix_pubsub_down_live_test.go`) but is excluded from CI; PG-down and GCS-down are absent |
| 11 | No lost committed work or duplicate authoritative transitions | invariant assertions over the four crash windows + duplicate/out-of-order delivery | PARTIAL (P2.1) |
| 12 | No sensitive document content or credentials in telemetry | redaction test + log/metric field audit | GAP |
| 13 | Operator can distinguish business exception from infrastructure failure | documented queue/state contract: missing-evidence, processing, retry-scheduled, failed, launched, launch-pending, reconcile-required | GAP |
| 14 | Monitoring artifacts and test evidence recorded against exact candidate SHA | P5.6 report naming the SHA, gate run IDs, and raw output | GAP |

`PARTIAL` rows are not passes. A row closes only when its evidence exists at
the candidate SHA.

## 5. Evidence rules

1. **Exact SHA only.** A green PR check on a branch tip is not P5 evidence (`docs/ci/RELEASE_CONTRACT.md` §1).
2. **Raw output.** Reports quote gate output; they do not summarise "all green".
3. **No fake green.** A test that passes with the behaviour removed is a defect, not evidence. Every criterion needs the negative control.
4. **Metric names are contract.** Renaming a series or changing a label shape requires an ADR and a deprecation window (`apps/api/internal/metrics/metrics.go:13-24`).
5. **No unbounded labels.** `claim_id`, `tenant_id`, document IDs, and free-text errors never become metric labels.
6. **No new vendor SDK** in application code; OpenTelemetry APIs only.

## 6. Sequencing

P5 starts only after the current stack merges and the merged SHA has fresh M9
posture and M8 live qualification (`docs/specs/06_PROGRESS.md` ladder, P3
record). Starting P5.1 against an unmerged branch would produce evidence bound
to a SHA that cannot be released, which is the defect P3 was written to prevent.

Recommended first slice: **P5.1 + KL-22**. KL-21 (the durable dead-letter
surface) was fixed before the candidate SHA was frozen, so dead-letter
observations are no longer lost; KL-22 is the remaining retry-contract decision
and must not be patched mechanically.
