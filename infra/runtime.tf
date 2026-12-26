variable "image_version" {
  type    = string
  default = "1.0.0-rc.1"
}

locals {
  registry = "us-central1-docker.pkg.dev/${var.project_id}/stare"
  shared = {
    QUEUE_DRIVER         = "pubsub"
    GOOGLE_CLOUD_PROJECT = var.project_id
  }
}

# Container-Optimized OS runs cloud-init at boot, including after a cold start.
resource "google_compute_instance" "engine" {
  for_each     = local.regions
  name         = "stare-${each.key}"
  zone         = each.value.zone
  machine_type = "e2-small"
  tags         = ["stare-engine"]
  boot_disk {
    initialize_params {
      image = "cos-cloud/cos-stable"
      size  = 10
    }
  }
  network_interface {
    subnetwork = google_compute_subnetwork.game[each.key].id
    network_ip = each.value.ip
    access_config { nat_ip = google_compute_address.ice[each.key].address }
  }
  service_account {
    email  = google_service_account.runtime["engine"].email
    scopes = ["cloud-platform"]
  }
  metadata = {
    user-data = "#cloud-config\n${yamlencode({
      write_files = [{
        path    = "/etc/systemd/system/stare-redis.service"
        content = <<-UNIT
        [Unit]
        After=docker.service network-online.target
        Requires=docker.service
        [Service]
        Environment=HOME=/var/lib/stare-redis
        StateDirectory=stare-redis
        StandardOutput=journal+console
        StandardError=journal+console
        ExecStartPre=-/usr/bin/docker rm -f stare-redis
        ExecStart=/usr/bin/docker run --rm --name stare-redis --network host --read-only --tmpfs /data:rw,noexec,nosuid,size=1m --user 65532:65532 --cap-drop ALL --security-opt no-new-privileges --entrypoint redis-server redis:7.4-alpine@sha256:7f7d30b7fdd09467bac58198a1f166dd69789d348d4fe859cccb20e0cf287fbe --bind 127.0.0.1 --protected-mode yes --save "" --appendonly no --maxmemory 128mb --maxmemory-policy noeviction
        ExecStop=/usr/bin/docker stop stare-redis
        Restart=always
        RestartSec=5
        UNIT
        }, {
        path    = "/etc/systemd/system/stare.service"
        content = <<-UNIT
        [Unit]
        After=docker.service network-online.target stare-redis.service
        Requires=docker.service
        Wants=stare-redis.service
        [Service]
        Environment=HOME=/var/lib/stare
        StateDirectory=stare
        StandardOutput=journal+console
        StandardError=journal+console
        ExecStartPre=/usr/bin/docker exec stare-redis redis-cli -e ping
        ExecStartPre=/usr/bin/docker-credential-gcr configure-docker --registries=us-central1-docker.pkg.dev
        ExecStartPre=-/usr/bin/docker rm -f stare
        ExecStart=/usr/bin/docker run --rm --name stare --pull always --network host --read-only --cap-drop ALL --security-opt no-new-privileges -e REGION=${each.key} -e REDIS_ADDR=127.0.0.1:6379 -e QUEUE_DRIVER=pubsub -e GOOGLE_CLOUD_PROJECT=${var.project_id} -e MILLSMESS_ICE_ADDR=:42000 -e MILLSMESS_ICE_IP=${google_compute_address.ice[each.key].address} -e MILLSMESS_ENGINE_MAX_SESSIONS=32 ${local.registry}/engine:${var.image_version}
        ExecStop=/usr/bin/docker stop stare
        Restart=always
        RestartSec=5
        UNIT
      }]
      # Host networking bypasses Docker's port forwarding. COS also filters
      # inbound packets locally, so mirror the VPC allowlist on every boot.
      runcmd = concat(
        [for region in local.regions : ["iptables", "-A", "INPUT", "-p", "tcp", "-s", region.cidr, "--dport", "8080", "-j", "ACCEPT"]],
        [for protocol in ["tcp", "udp"] : ["iptables", "-A", "INPUT", "-p", protocol, "--dport", "42000", "-j", "ACCEPT"]],
        [["systemctl", "daemon-reload"], ["systemctl", "start", "stare.service"]]
      )
    })}"
    block-project-ssh-keys = "TRUE"
  }
  depends_on = [google_artifact_registry_repository_iam_member.pull, google_pubsub_subscription_iam_member.consume]
}
resource "google_project_iam_custom_role" "power" {
  role_id     = "stareEnginePower"
  title       = "Start and stop Stare engines"
  permissions = ["compute.instances.get", "compute.instances.start", "compute.instances.stop"]
}
resource "google_compute_instance_iam_member" "power" {
  for_each      = google_compute_instance.engine
  instance_name = each.value.name
  zone          = each.value.zone
  role          = google_project_iam_custom_role.power.name
  member        = "serviceAccount:${google_service_account.runtime["inspector"].email}"
}

resource "google_cloud_run_v2_service" "inspector" {
  name = "stare-inspector"
  scaling { min_instance_count = 0 }
  location = local.regions.us.region
  ingress  = "INGRESS_TRAFFIC_INTERNAL_ONLY"
  template {
    service_account = google_service_account.runtime["inspector"].email
    scaling {
      min_instance_count = 1
      max_instance_count = 1
    }
    vpc_access {
      egress = "PRIVATE_RANGES_ONLY"
      network_interfaces {
        network    = google_compute_network.game.name
        subnetwork = google_compute_subnetwork.game["us"].name
      }
    }
    containers {
      image = "${local.registry}/inspector:${var.image_version}"
      resources {
        cpu_idle = false
        limits   = { cpu = "1", memory = "512Mi" }
      }
      dynamic "env" {
        for_each = merge(local.shared, {
          MILLSMESS_PROFILE = file("${path.module}/../examples/staring-contest/profile.json")
          ENGINE_ZONE_US    = local.regions.us.zone
          ENGINE_ZONE_EU    = local.regions.eu.zone
          ENGINE_HTTP_US    = "http://${local.regions.us.ip}:8080"
          ENGINE_HTTP_EU    = "http://${local.regions.eu.ip}:8080"
        })
        content {
          name  = env.key
          value = env.value
        }
      }
    }
  }
  depends_on = [google_compute_instance_iam_member.power]
}
resource "google_cloud_run_v2_service" "socket" {
  for_each = local.regions
  name     = "stare-socket-${each.key}"
  scaling { min_instance_count = 0 }
  location = each.value.region
  ingress  = "INGRESS_TRAFFIC_INTERNAL_LOAD_BALANCER"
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
          REGION        = each.key
          INSPECTOR_URL = google_cloud_run_v2_service.inspector.uri
          ENGINE_URL    = "ws://${each.value.ip}:8080"
        }
        content {
          name  = env.key
          value = env.value
        }
      }
    }
  }
}
# Ingress still restricts Inspector to the VPC and Socket to the load balancer.
resource "google_cloud_run_v2_service_iam_member" "invoke" {
  for_each = merge(google_cloud_run_v2_service.socket, { inspector = google_cloud_run_v2_service.inspector })
  name     = each.value.name
  location = each.value.location
  role     = "roles/run.invoker"
  member   = "allUsers"
}
resource "google_compute_region_network_endpoint_group" "socket" {
  for_each              = google_cloud_run_v2_service.socket
  name                  = each.value.name
  region                = each.value.location
  network_endpoint_type = "SERVERLESS"
  cloud_run { service = each.value.name }
}
resource "google_compute_backend_service" "socket" {
  for_each              = google_compute_region_network_endpoint_group.socket
  name                  = each.value.name
  load_balancing_scheme = "EXTERNAL_MANAGED"
  protocol              = "HTTP"
  backend { group = each.value.id }
}
