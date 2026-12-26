locals {
  regions = {
    us = { region = "us-central1", zone = "us-central1-a", cidr = "10.10.0.0/24", ip = "10.10.0.10" }
    eu = { region = "europe-west1", zone = "europe-west1-b", cidr = "10.20.0.0/24", ip = "10.20.0.10" }
  }
  domain = "staring-contest.millsmess.dev"
}
resource "google_compute_network" "game" {
  name                    = "stare"
  auto_create_subnetworks = false
}
resource "google_compute_subnetwork" "game" {
  for_each                 = local.regions
  name                     = "stare-${each.key}"
  network                  = google_compute_network.game.id
  region                   = each.value.region
  ip_cidr_range            = each.value.cidr
  private_ip_google_access = true
}
resource "google_artifact_registry_repository" "game" {
  location      = "us-central1"
  repository_id = "stare"
  format        = "DOCKER"
}
resource "google_service_account" "runtime" {
  for_each   = toset(["inspector", "engine", "socket"])
  account_id = "stare-${each.key}"
}
resource "google_pubsub_topic" "engine" {
  for_each = local.regions
  name     = "mme.${each.key}.engine.node-1"
}
resource "google_pubsub_subscription" "engine" {
  for_each                   = google_pubsub_topic.engine
  name                       = each.value.name
  topic                      = each.value.id
  enable_message_ordering    = true
  message_retention_duration = "600s"
  expiration_policy { ttl = "" }
}
resource "google_pubsub_topic_iam_member" "publish" {
  for_each = google_pubsub_topic.engine
  topic    = each.value.name
  role     = "roles/pubsub.publisher"
  member   = "serviceAccount:${google_service_account.runtime["inspector"].email}"
}
resource "google_pubsub_topic_iam_member" "inspect" {
  for_each = google_pubsub_topic.engine
  topic    = each.value.name
  role     = "roles/pubsub.viewer"
  member   = "serviceAccount:${google_service_account.runtime["inspector"].email}"
}
resource "google_pubsub_subscription_iam_member" "consume" {
  for_each     = google_pubsub_subscription.engine
  subscription = each.value.name
  role         = "roles/pubsub.subscriber"
  member       = "serviceAccount:${google_service_account.runtime["engine"].email}"
}
resource "google_pubsub_subscription_iam_member" "inspect" {
  for_each     = google_pubsub_subscription.engine
  subscription = each.value.name
  role         = "roles/pubsub.viewer"
  member       = "serviceAccount:${google_service_account.runtime["engine"].email}"
}
resource "google_artifact_registry_repository_iam_member" "pull" {
  repository = google_artifact_registry_repository.game.name
  location   = google_artifact_registry_repository.game.location
  role       = "roles/artifactregistry.reader"
  member     = "serviceAccount:${google_service_account.runtime["engine"].email}"
}
resource "google_compute_address" "ice" {
  for_each = local.regions
  region   = each.value.region
  name     = "stare-ice-${each.key}"
}
resource "google_compute_firewall" "media" {
  name          = "stare-ice"
  network       = google_compute_network.game.id
  target_tags   = ["stare-engine"]
  source_ranges = ["0.0.0.0/0"]
  dynamic "allow" {
    for_each = toset(["tcp", "udp"])
    content {
      protocol = allow.key
      ports    = ["42000"]
    }
  }
}
resource "google_compute_firewall" "private" {
  name          = "stare-private"
  network       = google_compute_network.game.id
  target_tags   = ["stare-engine"]
  source_ranges = [for r in local.regions : r.cidr]
  allow {
    protocol = "tcp"
    ports    = ["8080"]
  }
}
