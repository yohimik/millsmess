variable "game" {
  type    = string
  default = "stare"
  validation {
    condition     = contains(["stare", "arena", "classroom"], var.game)
    error_message = "Use stare, arena or classroom."
  }
}
variable "engine_nodes" {
  description = "Maximum VM slots per game and region, including the manager."
  type        = number
  default     = 2
  validation {
    condition     = contains([1, 2, 3, 4], var.engine_nodes)
    error_message = "Use one to four Engine nodes per region."
  }
}
locals {
  runtime_accounts = toset(["inspector", "engine", "socket", "notary"])
  regions = {
    us = { region = "us-central1", zone = "us-central1-a", cidr = "10.10.0.0/24", ip = "10.10.0.11" }
    eu = { region = "europe-west1", zone = "europe-west1-b", cidr = "10.20.0.0/24", ip = "10.20.0.11" }
  }
  slots = merge([for id, r in local.regions : {
    for n in range(1, var.engine_nodes + 1) : (n == 1 ? id : "${id}-${n}") => merge(r, {
      id = id, node = n, manager = r.ip, ip = cidrhost(r.cidr, 10 + n), previous = n > 1 ? "http://${cidrhost(r.cidr, 9 + n)}:8080" : ""
    })
  }]...)
  inboxes = { for key, slot in local.slots :
    key => "${var.game == "stare" ? "" : "${var.game}."}mme.${slot.id}.engine.node-${slot.node}"
  }
  engines  = { for id, r in local.regions : id => [for n in range(1, var.engine_nodes + 1) : "${cidrhost(r.cidr, 10 + n)}:8080"] }
  arena    = var.game == "arena"
  domain   = "${local.game_dir}.millsmess.dev"
  game_dir = var.game == "stare" ? "staring-contest" : var.game
}
resource "google_compute_network" "game" {
  name                    = var.game
  auto_create_subnetworks = false
}
resource "google_compute_subnetwork" "game" {
  for_each                 = local.regions
  name                     = "${var.game}-${each.key}"
  network                  = google_compute_network.game.id
  region                   = each.value.region
  ip_cidr_range            = each.value.cidr
  private_ip_google_access = true
}
resource "google_artifact_registry_repository" "game" {
  location      = "us-central1"
  repository_id = var.game
  format        = "DOCKER"
}
resource "google_service_account" "runtime" {
  for_each   = local.runtime_accounts
  account_id = "${var.game}-${each.key}"
}
resource "google_pubsub_topic" "engine" {
  for_each = local.slots
  name     = local.inboxes[each.key]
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

resource "google_compute_firewall" "media" {
  name          = "${var.game}-ice"
  network       = google_compute_network.game.id
  target_tags   = ["${var.game}-engine"]
  source_ranges = ["0.0.0.0/0"]
  dynamic "allow" {
    for_each = toset(["tcp", "udp"])
    content {
      protocol = allow.key
      ports    = local.arena ? ["42000", "42001"] : ["42000"]
    }
  }
}
resource "google_compute_firewall" "private" {
  name          = "${var.game}-private"
  network       = google_compute_network.game.id
  target_tags   = ["${var.game}-engine"]
  source_ranges = [for r in local.regions : r.cidr]
  allow {
    protocol = "tcp"
    ports    = ["8080"]
  }
}

# Host networking preserves the advertised ICE and native ports. Swarm
# membership is internal to one game's VPC. No published ingress mesh.
resource "google_compute_firewall" "swarm" {
  name        = "${var.game}-swarm"
  network     = google_compute_network.game.id
  source_tags = ["${var.game}-engine"]
  target_tags = ["${var.game}-engine"]
  allow {
    protocol = "tcp"
    ports    = ["2377", "7946", "6379"]
  }
  allow {
    protocol = "udp"
    ports    = ["7946", "4789"]
  }
}
