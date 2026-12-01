# ClaimOps runbooks

Operational procedures for the failures that need a human. Each runbook states
the signal that should page someone, how to bound the blast radius, what is safe
to retry, what must never be hand-edited, and how to prove recovery.

| Runbook | Covers | Status |
|---|---|---|
| [DLQ_REPLAY.md](DLQ_REPLAY.md) | Dead-lettered `document.ingested` events: inspection, controlled replay, ack | Written; alert wiring is P5.4 |

## Conventions

- **Exact identifiers only.** Use `claim_id`, `tenant_id`, `event_id`. Never paste document contents, OCR text, or credentials into an incident channel.
- **Read before you write.** Every procedure starts with a non-destructive inspection step. There is no "replay everything" button, and none should be added.
- **Idempotency is not permission to be careless.** The worker is idempotent for duplicate delivery (P2.1 restart-redelivery test), but replaying a message is still a production write: scope it, record it, verify it.
- **The database is not an operator surface.** Mutating `documents`, `investigations`, `workflow_launches`, or `outbox_events` by hand bypasses the state machine and the audit trail. Fix the input, replay the event, let the pipeline write.
- **An unproven recovery is not a recovery.** Each runbook ends with a verification query or command whose output you record in the incident.

## Gaps in this directory

- P5.4 adds alert definitions and owners for each runbook (no alert policies exist yet).
- P6 adds real-GCP verification for anything marked "P6 proof" — the emulators do not implement every managed behaviour.
