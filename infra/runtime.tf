variable "image_version" { type = string }

variable "notary_connections_per_principal" {
  description = "Maximum active connections per user across all regions combined."
  type        = number
  default     = 2
  validation {
    condition     = contains(range(1, 17), var.notary_connections_per_principal)
    error_message = "Use an integer from 1 to 16."
  }
}

locals {
  registry = "us-central1-docker.pkg.dev/${var.project_id}/${var.game}"
  shared = {
    QUEUE_DRIVER         = "pubsub"
    GOOGLE_CLOUD_PROJECT = var.project_id
  }
}

# Container-Optimized OS runs cloud-init at boot, including after a cold start.
resource "google_compute_instance_template" "engine" {
  for_each    = local.regions
  name_prefix = "${var.game}-${each.key}-"
  region      = each.value.region
  lifecycle { create_before_destroy = true }
  machine_type = "e2-small"
  tags         = ["${var.game}-engine"]
  disk {
    boot         = true
    auto_delete  = true
    source_image = "cos-cloud/cos-stable"
    disk_size_gb = 10
  }
  network_interface {
    subnetwork = google_compute_subnetwork.game[each.key].id
    network_ip = each.value.ip
    access_config {}
  }
  service_account {
    email  = google_service_account.runtime["engine"].email
    scopes = ["cloud-platform"]
  }
  metadata = {
    user-data = "#cloud-config\n${yamlencode({
      write_files = [{
        path    = "/etc/systemd/system/${var.game}-redis.service"
        content = <<-UNIT
        [Unit]
        After=docker.service network-online.target
        Requires=docker.service
        [Service]
        Environment=HOME=/var/lib/${var.game}-redis
        StateDirectory=${var.game}-redis
        StandardOutput=journal+console
        StandardError=journal+console
        ExecStartPre=-/usr/bin/docker rm -f ${var.game}-redis
        ExecStart=/usr/bin/docker run --rm --name ${var.game}-redis --network host --read-only --tmpfs /data:rw,noexec,nosuid,size=1m --user 65532:65532 --cap-drop ALL --security-opt no-new-privileges --entrypoint redis-server redis:7.4-alpine@sha256:7f7d30b7fdd09467bac58198a1f166dd69789d348d4fe859cccb20e0cf287fbe --bind 127.0.0.1 --protected-mode yes --save "" --appendonly no --maxmemory 128mb --maxmemory-policy noeviction
        ExecStop=/usr/bin/docker stop ${var.game}-redis
        Restart=always
        RestartSec=5
        UNIT
        }, {
        path    = "/etc/systemd/system/${var.game}.service"
        content = <<-UNIT
        [Unit]
        After=docker.service network-online.target ${var.game}-redis.service
        Requires=docker.service
        Wants=${var.game}-redis.service
        [Service]
        Environment=HOME=/var/lib/${var.game}
        StateDirectory=${var.game}
        StandardOutput=journal+console
        StandardError=journal+console
        ExecStartPre=/bin/sh -ec 'ip=$$(curl -fsS -H "Metadata-Flavor: Google" http://metadata.google.internal/computeMetadata/v1/instance/network-interfaces/0/access-configs/0/external-ip); echo MILLSMESS_ICE_IP=$$ip > /run/${var.game}.env'
        ExecStartPre=/usr/bin/docker exec ${var.game}-redis redis-cli -e ping
        ExecStartPre=/usr/bin/docker-credential-gcr configure-docker --registries=us-central1-docker.pkg.dev
        ExecStartPre=-/usr/bin/docker rm -f ${var.game}
        ExecStart=/usr/bin/docker run --rm --name ${var.game} --pull always --network host --read-only --cap-drop ALL --security-opt no-new-privileges -e REGION=${each.key} -e REDIS_ADDR=127.0.0.1:6379 -e QUEUE_DRIVER=pubsub -e GOOGLE_CLOUD_PROJECT=${var.project_id} -e MILLSMESS_ICE_ADDR=:42000 --env-file /run/${var.game}.env ${local.arena ? "-e MILLSMESS_GAME_ADDR=:42001 -e MILLSMESS_NAMESPACE=arena " : ""}-e ENGINE_ZONE=${each.value.zone} -e MILLSMESS_ENGINE_MAX_SESSIONS=32 ${local.registry}/engine:${var.image_version}
        ExecStop=/usr/bin/docker stop ${var.game}
        Restart=always
        RestartSec=5
        UNIT
      }]
      # Host networking bypasses Docker's port forwarding. COS also filters
      # inbound packets locally, so mirror the VPC allowlist on every boot.
      runcmd = concat(
        [for region in local.regions : ["iptables", "-A", "INPUT", "-p", "tcp", "-s", region.cidr, "--dport", "8080", "-j", "ACCEPT"]],
        [for protocol in ["tcp", "udp"] : ["iptables", "-A", "INPUT", "-p", protocol, "--dport", "42000", "-j", "ACCEPT"]],
        local.arena ? [for protocol in ["tcp", "udp"] : ["iptables", "-A", "INPUT", "-p", protocol, "--dport", "42001", "-j", "ACCEPT"]] : [],
        [["systemctl", "daemon-reload"], ["systemctl", "start", "${var.game}.service"]]
      )
    })}"
    block-project-ssh-keys = "TRUE"
  }
  depends_on = [google_artifact_registry_repository_iam_member.pull, google_pubsub_subscription_iam_member.consume]
}
resource "google_compute_instance_group_manager" "engine" {
  for_each           = local.regions
  name               = "${var.game}-${each.key}"
  base_instance_name = "${var.game}-${each.key}"
  zone               = each.value.zone
  version { instance_template = google_compute_instance_template.engine[each.key].self_link_unique }
  target_size = 0
  # Only Inspector and Engine control live size. Deployments never evict a game.
  lifecycle { ignore_changes = [target_size] }
}
resource "google_project_iam_custom_role" "power" {
  role_id     = "${var.game}EnginePower"
  title       = local.arena ? "Resize regional Arena Engine groups" : "Resize regional Stare Engine groups"
  permissions = ["compute.instanceGroupManagers.get", "compute.instanceGroupManagers.update"]
}
resource "google_project_iam_member" "power" {
  for_each = toset(["inspector", "engine"])
  project  = var.project_id
  role     = google_project_iam_custom_role.power.name
  member   = "serviceAccount:${google_service_account.runtime[each.key].email}"
  condition {
    title      = "${var.game}-engine-groups"
    expression = join(" || ", [for id, r in local.regions : "resource.name.endsWith('/zones/${r.zone}/instanceGroupManagers/${var.game}-${id}')"])
  }
}
resource "google_secret_manager_secret_iam_member" "guest" {
  secret_id = "${var.game}-guest"
  role      = "roles/secretmanager.secretAccessor"
  member    = "serviceAccount:${google_service_account.runtime["notary"].email}"
}
variable "default_region" {
  type    = string
  default = "us"
}
variable "directory_revision" {
  type        = number
  default     = 1
  description = "Increment when changing the default region or any directory entry."
}
data "google_project" "game" {}
locals {
  notary_url     = "https://${var.game}-notary-${data.google_project.game.number}.us-central1.run.app"
  inspector_urls = { for id, r in local.regions : id => "https://${var.game}-inspector${id == "us" ? "" : "-${id}"}-${data.google_project.game.number}.${r.region}.run.app" }
  directory = jsonencode({
    defaultId         = var.default_region
    directoryRevision = var.directory_revision
    regions = [for id, r in local.regions : {
      regionId        = id
      socketAddresses = ["wss://${var.game}-socket-${id}-${data.google_project.game.number}.${r.region}.run.app/"]
    }]
  })
}
moved {
  from = google_cloud_run_v2_service.inspector
  to   = google_cloud_run_v2_service.inspector["us"]
}
# All regions share one authority. Keep its hostname stable across directory changes.
resource "google_cloud_run_v2_service" "notary" {
  name     = "${var.game}-notary"
  location = local.regions.us.region
  ingress  = "INGRESS_TRAFFIC_ALL"
  scaling { min_instance_count = 0 }
  template {
    service_account                  = google_service_account.runtime["notary"].email
    timeout                          = "3600s"
    max_instance_request_concurrency = 1000
    scaling {
      min_instance_count = 0
      max_instance_count = 1
    }
    containers {
      image = "${local.registry}/notary:${var.image_version}"
      resources {
        cpu_idle = true
        limits   = { cpu = "1", memory = "512Mi" }
      }
      env {
        name = "AUTH_SIGNING_KEY"
        value_source {
          secret_key_ref {
            secret  = "${var.game}-guest"
            version = local.arena ? "1" : "2"
          }
        }
      }
      dynamic "env" {
        for_each = {
          REGION_DIRECTORY                           = local.directory
          SITE_BUCKET                                = google_storage_bucket.site.name
          SOCKET_SERVICE_ACCOUNT                     = google_service_account.runtime["socket"].email
          NOTARY_AUDIENCE                            = local.notary_url
          MILLSMESS_NOTARY_CONNECTIONS_PER_PRINCIPAL = tostring(var.notary_connections_per_principal)
        }
        content {
          name  = env.key
          value = env.value
        }
      }
    }
  }
  depends_on = [google_secret_manager_secret_iam_member.guest]
}

resource "google_cloud_run_v2_service" "inspector" {
  for_each = local.regions
  name     = each.key == "us" ? "${var.game}-inspector" : "${var.game}-inspector-${each.key}"
  scaling { min_instance_count = 0 }
  location = each.value.region
  ingress  = "INGRESS_TRAFFIC_INTERNAL_ONLY"
  template {
    service_account                  = google_service_account.runtime["inspector"].email
    timeout                          = "3600s"
    max_instance_request_concurrency = 1000
    scaling {
      min_instance_count = 0
      max_instance_count = 1
    }
    vpc_access {
      egress = "PRIVATE_RANGES_ONLY"
      network_interfaces {
        network    = google_compute_network.game.name
        subnetwork = google_compute_subnetwork.game[each.key].name
      }
    }
    containers {
      image = "${local.registry}/inspector:${var.image_version}"
      resources {
        cpu_idle = true
        limits   = { cpu = "1", memory = "512Mi" }
      }
      dynamic "env" {
        for_each = merge(local.shared, local.arena ? { MILLSMESS_NAMESPACE = "arena", MILLSMESS_AUDIO = "1" } : {}, {
          MILLSMESS_PROFILE = file("${path.module}/../examples/${local.game_dir}/profile.json")
          REGION            = each.key
          ENGINE_ZONE       = each.value.zone
          ENGINE_HTTP       = "http://${each.value.ip}:8080"
        })
        content {
          name  = env.key
          value = env.value
        }
      }
    }
  }
  depends_on = [google_project_iam_member.power]
}
resource "google_cloud_run_v2_service" "socket" {
  for_each = local.regions
  name     = "${var.game}-socket-${each.key}"
  scaling { min_instance_count = 0 }
  location = each.value.region
  ingress  = "INGRESS_TRAFFIC_ALL"
  template {
    timeout         = "3600s"
    service_account = google_service_account.runtime["socket"].email
    scaling { max_instance_count = 3 }
    vpc_access {
      egress = "ALL_TRAFFIC"
      network_interfaces {
        network    = google_compute_network.game.name
        subnetwork = google_compute_subnetwork.game[each.key].name
      }
    }
    containers {
      image = "${local.registry}/socket:${var.image_version}"
      dynamic "env" {
        for_each = {
          REGION             = each.key
          GAME_ORIGIN        = "https://${local.domain}"
          INSPECTOR_URL      = local.inspector_urls[each.key]
          INSPECTOR_AUDIENCE = local.inspector_urls[each.key]
          NOTARY_URL         = local.notary_url
          NOTARY_AUDIENCE    = local.notary_url
          ENGINE_URL         = "ws://${each.value.ip}:8080"
        }
        content {
          name  = env.key
          value = env.value
        }
      }
    }
  }
}
resource "google_cloud_run_v2_service_iam_member" "invoke" {
  for_each = merge(google_cloud_run_v2_service.socket, { notary = google_cloud_run_v2_service.notary })
  name     = each.value.name
  location = each.value.location
  role     = "roles/run.invoker"
  member   = "allUsers"
}

# Only the Socket service account can report a verified principal.
resource "google_cloud_run_v2_service_iam_member" "placement" {
  for_each = google_cloud_run_v2_service.inspector
  name     = each.value.name
  location = each.value.location
  role     = "roles/run.invoker"
  member   = "serviceAccount:${google_service_account.runtime["socket"].email}"
}
