# Each rollout starts empty. Resolve IDs from known inputs, never from planned
# resource attributes. A missing object or denied read must stop the plan.
locals {
  project_path = "projects/${var.project_id}"
  repository   = "${local.project_path}/locations/us-central1/repositories/${var.game}"
  accounts     = { for name in local.runtime_accounts : name => "${var.game}-${name}@${var.project_id}.iam.gserviceaccount.com" }
  power_role   = "${local.project_path}/roles/${var.game}EnginePower"
  sockets      = { for key, region in local.regions : key => "${local.project_path}/locations/${region.region}/services/${var.game}-socket-${key}" }
  notary       = "${local.project_path}/locations/${local.regions.us.region}/services/${var.game}-notary"
  placement    = { for key, region in local.regions : key => "${local.project_path}/locations/${region.region}/services/${local.inspectors[key]}" }
}

import {
  to = google_compute_network.game
  id = "${local.project_path}/global/networks/${var.game}"
}
import {
  for_each = local.regions
  to       = google_compute_subnetwork.game[each.key]
  id       = "${local.project_path}/regions/${each.value.region}/subnetworks/${var.game}-${each.key}"
}
import {
  to = google_compute_firewall.media
  id = "${local.project_path}/global/firewalls/${var.game}-ice"
}
import {
  to = google_compute_firewall.private
  id = "${local.project_path}/global/firewalls/${var.game}-private"
}
import {
  to = google_compute_firewall.swarm
  id = "${local.project_path}/global/firewalls/${var.game}-swarm"
}

import {
  to = google_artifact_registry_repository.game
  id = local.repository
}
import {
  for_each = local.accounts
  to       = google_service_account.runtime[each.key]
  id       = "${local.project_path}/serviceAccounts/${each.value}"
}
import {
  to = google_artifact_registry_repository_iam_member.pull
  id = "${local.repository} roles/artifactregistry.reader serviceAccount:${local.accounts.engine}"
}

import {
  for_each = local.inboxes
  to       = google_pubsub_topic.engine[each.key]
  id       = "${local.project_path}/topics/${each.value}"
}
import {
  for_each = local.inboxes
  to       = google_pubsub_subscription.engine[each.key]
  id       = "${local.project_path}/subscriptions/${each.value}"
}
import {
  for_each = local.inboxes
  to       = google_pubsub_topic_iam_member.publish[each.key]
  id       = "${local.project_path}/topics/${each.value} roles/pubsub.publisher serviceAccount:${local.accounts.inspector}"
}
import {
  for_each = local.inboxes
  to       = google_pubsub_topic_iam_member.inspect[each.key]
  id       = "${local.project_path}/topics/${each.value} roles/pubsub.viewer serviceAccount:${local.accounts.inspector}"
}
import {
  for_each = local.inboxes
  to       = google_pubsub_subscription_iam_member.consume[each.key]
  id       = "${local.project_path}/subscriptions/${each.value} roles/pubsub.subscriber serviceAccount:${local.accounts.engine}"
}
import {
  for_each = local.inboxes
  to       = google_pubsub_subscription_iam_member.inspect[each.key]
  id       = "${local.project_path}/subscriptions/${each.value} roles/pubsub.viewer serviceAccount:${local.accounts.engine}"
}

# Templates have generated names. Follow the one version the group actually
# serves, even when scaled to zero. Reject other projects, games and slots.
data "google_compute_instance_group_manager" "current" {
  for_each = local.slots
  name     = "${var.game}-${each.key}"
  zone     = each.value.zone
}
import {
  for_each = local.slots
  to       = google_compute_instance_template.engine[each.key]
  id = regex(
    "(?:^|/)(${local.project_path}/global/instanceTemplates/${var.game}-${each.key}-[0-9]+)(?:[?].*)?$",
    one(data.google_compute_instance_group_manager.current[each.key].version).instance_template
  )[0]
}
import {
  for_each = local.slots
  to       = google_compute_instance_group_manager.engine[each.key]
  id       = "${local.project_path}/zones/${each.value.zone}/instanceGroupManagers/${var.game}-${each.key}"
}
import {
  to = google_project_iam_custom_role.power
  id = local.power_role
}
# The same Engine principal and role appear under two different conditions.
import {
  for_each = toset(["inspector", "engine"])
  to       = google_project_iam_member.power[each.key]
  id       = "${var.project_id} ${local.power_role} serviceAccount:${local.accounts[each.key]} ${var.game}-engine-groups"
}
import {
  for_each = var.engine_nodes > 1 ? [0] : []
  to       = google_project_iam_member.worker_power[each.value]
  id       = "${var.project_id} ${local.power_role} serviceAccount:${local.accounts.engine} ${var.game}-engine-worker-groups"
}
import {
  to = google_secret_manager_secret_iam_member.guest
  id = "${local.project_path}/secrets/${var.game}-guest roles/secretmanager.secretAccessor serviceAccount:${local.accounts.notary}"
}

import {
  to = google_cloud_run_v2_service.notary
  id = local.notary
}
import {
  for_each = local.sockets
  to       = google_cloud_run_v2_service.socket[each.key]
  id       = each.value
}
import {
  for_each = local.placement
  to       = google_cloud_run_v2_service.inspector[each.key]
  id       = each.value
}
import {
  for_each = merge(local.sockets, { notary = local.notary })
  to       = google_cloud_run_v2_service_iam_member.invoke[each.key]
  id       = "${each.value} roles/run.invoker allUsers"
}
import {
  for_each = local.placement
  to       = google_cloud_run_v2_service_iam_member.placement[each.key]
  id       = "${each.value} roles/run.invoker serviceAccount:${local.accounts.socket}"
}

import {
  to = google_storage_bucket.site
  id = "${var.project_id}-${var.game}-client"
}
import {
  to = google_storage_bucket_iam_member.public
  id = "${var.project_id}-${var.game}-client roles/storage.objectViewer allUsers"
}
import {
  to = google_cloud_run_domain_mapping.site
  id = "locations/${local.regions.us.region}/namespaces/${var.project_id}/domainmappings/${local.domain}"
}
import {
  to = google_dns_record_set.site
  id = "${local.project_path}/managedZones/millsmess-dev/rrsets/${local.domain}./CNAME"
}
