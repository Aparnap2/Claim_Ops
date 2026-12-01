# Pub/Sub topology: document.ingested topic, push subscription to the
# worker service (OIDC), DLQ topic for poison messages after
# push_max_delivery_attempts redeliveries, and a durable pull subscription on
# that DLQ topic so exhausted messages are inspectable and replayable.
#
# KL-21: a topic with no subscription discards everything published to it.
# The dead_letter_policy below forwarded messages into a topic nobody read,
# so exhausted retries were silently lost. The dlq_pull subscription is the
# operator surface; without it the dead-letter path is a no-op.

resource "google_pubsub_topic" "documents" {
  name       = "document.ingested"
  depends_on = [google_project_service.apis]
}

resource "google_pubsub_topic" "documents_dlq" {
  name = "document.ingested-dlq"
}

resource "google_pubsub_subscription" "worker_push" {
  name  = "document.ingested-worker"
  topic = google_pubsub_topic.documents.id

  ack_deadline_seconds       = 60
  message_retention_duration = "604800s" # 7d

  push_config {
    push_endpoint = "${google_cloud_run_v2_service.worker.uri}/events/document-ingested"
    oidc_token {
      service_account_email = google_service_account.push_invoker.email
      # Static agreed audience (var.push_audience) instead of the worker URL:
      # avoids a create-time cycle (worker URI is computed) while keeping a
      # sender+receiver shared secret binding. Both sides must match.
      audience = var.push_audience
    }
  }

  retry_policy {
    minimum_backoff = "10s"
    maximum_backoff = "600s"
  }

  dead_letter_policy {
    dead_letter_topic     = google_pubsub_topic.documents_dlq.id
    max_delivery_attempts = var.push_max_delivery_attempts
  }

  expiration_policy {
    ttl = "" # never expire; an expired sub silently drops the pipeline
  }
}

# Operator-facing DLQ. No push endpoint: messages are held, not delivered,
# until an operator pulls them by hand (docs/runbooks/DLQ_REPLAY.md).
#
#   * ttl = "" is load-bearing. Google deletes an idle subscription after 31
#     days by default. A DLQ is idle by construction, so the default policy
#     would erase the evidence we just made durable.
#   * 7d retention matches the source subscription, so a message cannot be
#     replayed into a topic whose own retention already dropped the context.
#   * No dead_letter_policy here: a DLQ that forwards to another DLQ only
#     moves the loss one hop further away from the operator.
resource "google_pubsub_subscription" "documents_dlq_pull" {
  name  = "document.ingested-dlq-pull"
  topic = google_pubsub_topic.documents_dlq.id

  ack_deadline_seconds       = 600
  message_retention_duration = "604800s" # 7d, same as the worker subscription

  retry_policy {
    minimum_backoff = "10s"
    maximum_backoff = "600s"
  }

  expiration_policy {
    ttl = "" # never expire: an idle DLQ subscription must not disappear
  }
}
