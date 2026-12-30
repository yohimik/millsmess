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
  for_each    = local.slots
  name_prefix = "${var.game}-${each.key}-"
  region      = each.value.region
  lifecycle { create_before_destroy = true }
  machine_type = "e2-micro"
  tags         = ["${var.game}-engine"]
  disk {
    boot         = true
    auto_delete  = true
    source_image = "cos-cloud/cos-stable"
    disk_size_gb = 10
  }
  network_interface {
    subnetwork = google_compute_subnetwork.game[each.value.id].id
    network_ip = each.value.ip
    access_config {}
  }
  service_account {
    email  = google_service_account.runtime["engine"].email
    scopes = ["cloud-platform"]
  }
  metadata = {
    # Cloud-init runs on each fresh, disposable node. The manager runs rooms
    # too. There is one Redis service and one global Engine task per node.
    user-data = "#cloud-config\n${yamlencode({
      runcmd = [
        ["bash", "-ec", <<-BOOT
         set -o pipefail
         export HOME=/var/lib/${var.game}
         mkdir -p "$HOME"
         meta=http://metadata.google.internal/computeMetadata/v1
         # COS enables live restore. Docker refuses Swarm init and join with
         # that setting. Preserve the image's other daemon options.
         if [ "$(docker info --format '{{.LiveRestoreEnabled}}')" = true ]; then
           sed -i -E 's/("live-restore"[[:space:]]*:[[:space:]]*)true/\1false/' /etc/docker/daemon.json
           systemctl restart docker.service
         fi
         test "$(docker info --format '{{.LiveRestoreEnabled}}')" = false
         public=$(curl -fsS -H "Metadata-Flavor: Google" "$meta/instance/network-interfaces/0/access-configs/0/external-ip")
         printf '{"Node":${each.value.node},"Count":${var.engine_nodes},"PublicIP":"%s","Cores":0.25,"Previous":"${each.value.previous}"}\n' "$public" > /run/engine-node.json
         chmod 0444 /run/engine-node.json
         for subnet in ${join(" ", [for r in local.regions : r.cidr])}; do
           iptables -A INPUT -s "$subnet" -p tcp --dport 8080 -j ACCEPT
         done
         for protocol in tcp udp; do
           for port in ${local.arena ? "42000 42001" : "42000"}; do
             iptables -A INPUT -p "$protocol" --dport "$port" -j ACCEPT
           done
         done
         iptables -A INPUT -s ${each.value.cidr} -p tcp -m multiport --dports 2377,7946,6379 -j ACCEPT
         iptables -A INPUT -s ${each.value.cidr} -p udp -m multiport --dports 7946,4789 -j ACCEPT
         docker-credential-gcr configure-docker --registries=us-central1-docker.pkg.dev
         image=${local.registry}/engine:${var.image_version}
         docker pull "$image"
         auth=$(curl -fsS -H "Metadata-Flavor: Google" "$meta/instance/service-accounts/default/token" | sed -E 's/.*"access_token"[ ]*:[ ]*"([^"]+)".*/\1/')
         object="https://storage.googleapis.com/${var.project_id}-${var.game}-swarm/${each.value.id}"
         if [ ${each.value.node} -eq 1 ]; then
           docker swarm init --advertise-addr ${each.value.ip} --listen-addr ${each.value.ip}:2377 --default-addr-pool 172.30.0.0/16 >/dev/null
           head -c 36 /dev/urandom | base64 | docker secret create redis-auth - >/dev/null
           docker service create --detach --name redis --network host --constraint 'node.role==manager' --secret redis-auth \
             --user 65532:65532 --read-only --mount type=tmpfs,destination=/data,tmpfs-size=1048576 \
             --entrypoint sh redis:7.4-alpine@sha256:7f7d30b7fdd09467bac58198a1f166dd69789d348d4fe859cccb20e0cf287fbe \
             -ec 'exec redis-server --bind 127.0.0.1 ${each.value.ip} --requirepass "$(cat /run/secrets/redis-auth)" --save "" --appendonly no --maxmemory 128mb --maxmemory-policy noeviction'
           %{if var.game == "classroom"~}
           %{if var.classroom_recording_encryption~}
           printf '%s' '${base64encode(data.google_kms_crypto_key_version.classroom[each.value.id].public_key[0].pem)}' | base64 -d | docker config create recording-public - >/dev/null
           %{endif~}
           printf '%s' '${base64encode(local.classroom_recordings[each.value.id].config)}' | base64 -d | docker config create recording-settings - >/dev/null
           %{endif~}
           docker service create --detach --name engine --mode global --network host --read-only --cap-drop ALL \
             --no-resolve-image --secret redis-auth --mount type=bind,src=/run/engine-node.json,dst=/node.json,readonly \
             ${var.game == "classroom" && var.classroom_recording_encryption ? "--config source=recording-public,target=/recording-public.pem" : ""} \
             ${var.game == "classroom" ? "--config source=recording-settings,target=/recording.json -e MILLSMESS_MODE=standard -e MILLSMESS_RECORDING_CONFIG=/recording.json" : ""} \
             -e MILLSMESS_FLEET_FILE=/node.json -e REGION=${each.value.id} -e REDIS_ADDR=${each.value.manager}:6379 -e REDIS_PASSWORD_FILE=/run/secrets/redis-auth \
             -e QUEUE_DRIVER=pubsub -e GOOGLE_CLOUD_PROJECT=${var.project_id} -e MILLSMESS_ICE_ADDR=:42000 \
             ${local.arena ? "-e MILLSMESS_GAME_ADDR=:42001 -e MILLSMESS_NAMESPACE=arena" : var.game == "stare" ? "" : "-e MILLSMESS_NAMESPACE=${var.game}"} \
             -e ENGINE_ZONE=${each.value.zone} -e MILLSMESS_ENGINE_MAX_SESSIONS=32 "$image"
           docker swarm join-token -q worker | curl -fsS -H "Authorization: Bearer $auth" -X PUT -H "Content-Type: text/plain" --data-binary @- "$object"
         else
           token=$(curl -fsS -H "Authorization: Bearer $auth" "$object")
           docker swarm join --advertise-addr ${each.value.ip} --token "$token" ${each.value.manager}:2377
         fi
         BOOT
        ]
      ]
    })}"
    block-project-ssh-keys = "TRUE"
  }
  depends_on = [google_artifact_registry_repository_iam_member.pull, google_pubsub_subscription_iam_member.consume]
}
resource "google_compute_instance_group_manager" "engine" {
  for_each           = local.slots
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
  title       = "Resize regional ${title(var.game)} Engine groups"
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
            version = var.game == "stare" ? "2" : "1"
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
        for_each = merge(local.shared, var.game == "stare" ? {} : { MILLSMESS_NAMESPACE = var.game, MILLSMESS_AUDIO = "1" }, {
          MILLSMESS_PROFILE = file("${path.module}/../examples/${local.game_dir}/profile.json")
          REGION            = each.key
          ENGINE_ZONE       = each.value.zone
          ENGINE_HTTP       = join(",", formatlist("http://%s", local.engines[each.key]))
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
          ENGINE_URL         = join(",", formatlist("ws://%s", local.engines[each.key]))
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

resource "google_project_iam_member" "worker_power" {
  project = var.project_id
  role    = google_project_iam_custom_role.power.name
  member  = "serviceAccount:${google_service_account.runtime["engine"].email}"
  condition {
    title      = "${var.game}-engine-worker-groups"
    expression = join(" || ", [for id, r in local.slots : "resource.name.endsWith('/zones/${r.zone}/instanceGroupManagers/${var.game}-${id}')" if r.node > 1])
  }
  count = var.engine_nodes > 1 ? 1 : 0
}
