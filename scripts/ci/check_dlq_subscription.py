#!/usr/bin/env python3
"""Fail closed when a dead-letter topic has nothing reading it.

Why this exists (KL-21): `dead_letter_policy` forwards poisoned messages to a
topic. A topic with no subscription discards every message published to it, so
the policy silently becomes a delete. The Terraform plan stays green, the
subscription resource list looks plausible, and the only signal that the DLQ
is a black hole is a message that never arrives.

This check reads the HCL in infra/terraform and requires, for every
`dead_letter_topic` reference:

  1. at least one `google_pubsub_subscription` attached to that topic;
  2. `expiration_policy { ttl = "" }` on it — Google deletes an idle
     subscription after 31 days by default, and a DLQ is idle by construction;
  3. an explicit `message_retention_duration`, so the retention window is a
     reviewed decision rather than a provider default.

It is a structural guard, not proof of forwarding. The Pub/Sub emulator does
not implement `dead_letter_policy`, so real forwarding is a P6/staging check
(docs/KNOWN_LIMITATIONS.md KL-21). This check only prevents the specific
regression where the durable surface is deleted or never created.

Run: python3 scripts/ci/check_dlq_subscription.py [--self-test]
"""

from __future__ import annotations

import re
import sys
from dataclasses import dataclass
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]
TF_DIR = ROOT / "infra" / "terraform"

RESOURCE_RE = re.compile(r'resource\s+"(?P<type>[A-Za-z0-9_]+)"\s+"(?P<name>[A-Za-z0-9_-]+)"\s*\{')
RESOURCE_REF = r"[A-Za-z0-9_]+\.[A-Za-z0-9_-]+\.[A-Za-z0-9_]+"
DEAD_LETTER_REF_RE = re.compile(rf"dead_letter_topic\s*=\s*(?P<ref>{RESOURCE_REF})")
TOPIC_REF_RE = re.compile(rf"(?m)^\s*topic\s*=\s*(?P<ref>{RESOURCE_REF})")
RETENTION_RE = re.compile(r"(?m)^\s*message_retention_duration\s*=")
EXPIRATION_BLOCK_RE = re.compile(r"expiration_policy\s*\{(?P<body>[^}]*)\}")
NEVER_EXPIRE_TTL_RE = re.compile(r'ttl\s*=\s*"(?:|0s)"')


def _never_expires(body: str) -> bool:
    """True when an expiration_policy block sets ttl to empty or 0s (never)."""
    return any(
        NEVER_EXPIRE_TTL_RE.search(m.group("body")) for m in EXPIRATION_BLOCK_RE.finditer(body)
    )


@dataclass(frozen=True)
class Block:
    kind: str
    name: str
    body: str
    source: str


def _blocks(text: str, source: str) -> list[Block]:
    """Return resource blocks, matching braces naively but consistently.

    Terraform interpolation can contain braces (`${...}`), and this parser
    counts them. That is deliberate: the point is to fail loudly on shapes it
    cannot read, not to silently mis-parse them.
    """
    out: list[Block] = []
    for match in RESOURCE_RE.finditer(text):
        depth = 1
        i = match.end()
        while i < len(text) and depth:
            if text[i] == "{":
                depth += 1
            elif text[i] == "}":
                depth -= 1
            i += 1
        if depth:
            kind = f"{match.group('type')}.{match.group('name')}"
            raise ValueError(f"{source}: unterminated block {kind}")
        out.append(
            Block(match.group("type"), match.group("name"), text[match.end() : i - 1], source)
        )
    return out


def topic_refs(sub: Block) -> set[str]:
    """Every topic reference a subscription block declares."""
    return {m.group("ref") for m in TOPIC_REF_RE.finditer(sub.body)}


def violations(files: dict[str, str]) -> list[str]:
    """Return human-readable problems; empty means the guard passes."""
    blocks: list[Block] = []
    for source, text in files.items():
        blocks.extend(_blocks(text, source))

    subs = [b for b in blocks if b.kind == "google_pubsub_subscription"]
    problems: list[str] = []

    dead_topics: dict[str, str] = {}
    for b in blocks:
        for m in DEAD_LETTER_REF_RE.finditer(b.body):
            dead_topics[m.group("ref")] = f"{b.source}:{b.kind}.{b.name}"

    if not dead_topics:
        # No dead-letter policy at all is not this guard's business, but say so
        # rather than reporting a vacuous pass.
        print("check_dlq_subscription: no dead_letter_topic declared; nothing to verify")

    for topic_ref, origin in sorted(dead_topics.items()):
        attached = [s for s in subs if topic_ref in topic_refs(s)]
        if not attached:
            problems.append(
                f"{origin} forwards to {topic_ref}, but no subscription reads it. "
                "Pub/Sub discards messages published to a topic with no subscriber (KL-21)."
            )
            continue
        for s in attached:
            label = f"{s.source}:google_pubsub_subscription.{s.name}"
            if not _never_expires(s.body):
                problems.append(
                    f"{label} reads dead-letter topic {topic_ref} but has no "
                    '`expiration_policy { ttl = "" }`. Google deletes an idle subscription '
                    "after 31 days; an idle DLQ subscription would erase itself."
                )
            if not RETENTION_RE.search(s.body):
                problems.append(
                    f"{label} reads dead-letter topic {topic_ref} but sets no explicit "
                    "message_retention_duration."
                )
    return problems


def self_test() -> int:
    good = """
resource "google_pubsub_topic" "dlq" { name = "x-dlq" }
resource "google_pubsub_subscription" "dlq_pull" {
  name  = "x-dlq-pull"
  topic = google_pubsub_topic.dlq.id
  message_retention_duration = "604800s"
  expiration_policy {
    ttl = ""
  }
}
resource "google_pubsub_subscription" "worker" {
  topic = google_pubsub_topic.documents.id
  dead_letter_policy {
    dead_letter_topic     = google_pubsub_topic.dlq.id
    max_delivery_attempts = 5
  }
}
"""
    no_subscriber = """
resource "google_pubsub_topic" "dlq" { name = "x-dlq" }
resource "google_pubsub_subscription" "worker" {
  topic = google_pubsub_topic.documents.id
  dead_letter_policy {
    dead_letter_topic = google_pubsub_topic.dlq.id
  }
}
"""
    expiring = """
resource "google_pubsub_topic" "dlq" { name = "x-dlq" }
resource "google_pubsub_subscription" "dlq_pull" {
  topic = google_pubsub_topic.dlq.id
  message_retention_duration = "604800s"
  expiration_policy {
    ttl = "2678400s"
  }
}
resource "google_pubsub_subscription" "worker" {
  dead_letter_policy { dead_letter_topic = google_pubsub_topic.dlq.id }
}
"""
    cases = [
        ("fix present", {"good.tf": good}, []),
        ("topic with no subscriber", {"bad.tf": no_subscriber}, ["no subscription reads it"]),
        ("expiring subscription", {"bad.tf": expiring}, ["has no `expiration_policy"]),
    ]
    failed = 0
    for label, files, expected in cases:
        got = violations(files)
        ok = all(any(fragment in g for g in got) for fragment in expected) if expected else not got
        if not ok:
            failed += 1
            print(
                f"self-test FAILED: {label}\n  expected: {expected}\n  got: {got}",
                file=sys.stderr,
            )
        else:
            print(f"self-test ok: {label}")
    return 1 if failed else 0


def main(argv: list[str]) -> int:
    if "--self-test" in argv:
        return self_test()

    files = {p.name: p.read_text() for p in sorted(TF_DIR.glob("*.tf"))}
    if not files:
        print(f"check_dlq_subscription: no .tf files under {TF_DIR}", file=sys.stderr)
        return 1

    problems = violations(files)
    if problems:
        for p in problems:
            print(f"::error::{p}", file=sys.stderr)
        return 1
    print(f"check_dlq_subscription: ok ({len(files)} files)")
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
