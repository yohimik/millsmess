# The administrator rebuilds this inventory independently of game releases.
# IAM imports identify conditional grants by title as well as role and member.
data "google_project" "current" {}

locals {
  pool_path = "projects/${data.google_project.current.number}/locations/global/workloadIdentityPools/stare-release"
  releaser  = "stare-releaser@millsmess.iam.gserviceaccount.com"
  principal = "serviceAccount:${local.releaser}"
  rings     = { for id, region in local.recording_regions : id => "projects/millsmess/locations/${region}/keyRings/classroom-recordings" }
}

import {
  to = google_iam_workload_identity_pool.release
  id = "projects/millsmess/locations/global/workloadIdentityPools/stare-release"
}
import {
  to = google_iam_workload_identity_pool_provider.github
  id = "projects/millsmess/locations/global/workloadIdentityPools/stare-release/providers/github"
}
import {
  to = google_service_account.release
  id = "projects/millsmess/serviceAccounts/${local.releaser}"
}
import {
  to = google_service_account_iam_member.federation
  id = "projects/millsmess/serviceAccounts/${local.releaser} roles/iam.workloadIdentityUser principalSet://iam.googleapis.com/${local.pool_path}/attribute.repository_id/1361488944"
}

import {
  to = google_project_iam_custom_role.deploy
  id = "projects/millsmess/roles/stareDeploy"
}
import {
  to = google_project_iam_custom_role.rollout
  id = "projects/millsmess/roles/stareRollout"
}
import {
  to = google_project_iam_custom_role.create_game_vm
  id = "projects/millsmess/roles/millsmessGameVMCreate"
}
import {
  to = google_project_iam_custom_role.arena_boot
  id = "projects/millsmess/roles/millsmessArenaBoot"
}
import {
  to = google_project_iam_custom_role.classroom_archive_writer
  id = "projects/millsmess/roles/classroomArchiveWriter"
}
import {
  to = google_project_iam_custom_role.classroom_public_key
  id = "projects/millsmess/roles/classroomArchivePublicKey"
}

import {
  to = google_project_iam_member.deploy
  id = "millsmess projects/millsmess/roles/stareDeploy ${local.principal}"
}
import {
  to = google_project_iam_member.create_game_vm
  id = "millsmess projects/millsmess/roles/millsmessGameVMCreate ${local.principal} regional-game-vm-names"
}
import {
  to = google_project_iam_member.classroom_vm
  id = "millsmess projects/millsmess/roles/millsmessGameVMCreate ${local.principal} classroom-regional-vms"
}
import {
  to = google_project_iam_member.arena_boot
  id = "millsmess projects/millsmess/roles/millsmessArenaBoot ${local.principal} arena-regional-boot-resources"
}
import {
  to = google_project_iam_member.stare_boot
  id = "millsmess projects/millsmess/roles/millsmessArenaBoot ${local.principal} stare-regional-boot-resources"
}
import {
  to = google_project_iam_member.classroom_boot
  id = "millsmess projects/millsmess/roles/millsmessArenaBoot ${local.principal} classroom-regional-boot-resources"
}
import {
  to = google_project_iam_member.engine
  id = "millsmess projects/millsmess/roles/stareRollout ${local.principal} game-engine-rollouts"
}
import {
  to = google_project_iam_member.arena_engine
  id = "millsmess projects/millsmess/roles/stareRollout ${local.principal} arena-engine-rollouts"
}
import {
  to = google_project_iam_member.worker_rollouts
  id = "millsmess projects/millsmess/roles/stareRollout ${local.principal} regional-engine-worker-rollouts"
}
import {
  to = google_project_iam_member.classroom_engine
  id = "millsmess projects/millsmess/roles/stareRollout ${local.principal} classroom-engine-rollouts"
}

import {
  for_each = local.services
  to       = google_cloud_run_v2_service_iam_member.runtime[each.key]
  id       = "projects/millsmess/locations/${each.value}/services/${each.key} projects/millsmess/roles/stareRollout ${local.principal}"
}
import {
  for_each = local.accounts
  to       = google_service_account_iam_member.act_as[each.key]
  id       = "projects/millsmess/serviceAccounts/${each.key}@millsmess.iam.gserviceaccount.com roles/iam.serviceAccountUser ${local.principal}"
}
import {
  for_each = local.games
  to       = google_artifact_registry_repository_iam_member.images[each.key]
  id       = "projects/millsmess/locations/us-central1/repositories/${each.key} roles/artifactregistry.writer ${local.principal}"
}
import {
  for_each = local.games
  to       = google_storage_bucket_iam_member.site[each.key]
  id       = "millsmess-${each.key}-client roles/storage.objectAdmin ${local.principal}"
}
import {
  for_each = local.games
  to       = google_storage_bucket.swarm[each.key]
  id       = "millsmess-${each.key}-swarm"
}
import {
  for_each = local.games
  to       = google_storage_bucket_iam_member.swarm[each.key]
  id       = "millsmess-${each.key}-swarm roles/storage.objectUser serviceAccount:${each.key}-engine@millsmess.iam.gserviceaccount.com"
}

import {
  for_each = local.recording_regions
  to       = google_storage_bucket.classroom_recordings[each.key]
  id       = "millsmess-classroom-recordings-${each.key}"
}
import {
  for_each = local.recording_regions
  to       = google_storage_bucket_iam_member.classroom_archive_writer[each.key]
  id       = "millsmess-classroom-recordings-${each.key} projects/millsmess/roles/classroomArchiveWriter serviceAccount:classroom-engine@millsmess.iam.gserviceaccount.com"
}
import {
  to = google_project_service.classroom_kms
  id = "millsmess/cloudkms.googleapis.com"
}
import {
  for_each = local.rings
  to       = google_kms_key_ring.classroom[each.key]
  id       = each.value
}
import {
  for_each = local.rings
  to       = google_kms_crypto_key.classroom[each.key]
  id       = "${each.value}/cryptoKeys/archive"
}
import {
  for_each = local.rings
  to       = google_kms_crypto_key_iam_member.classroom_public_key[each.key]
  id       = "${each.value}/cryptoKeys/archive projects/millsmess/roles/classroomArchivePublicKey ${local.principal}"
}
import {
  for_each = local.recording_regions
  to       = google_pubsub_topic.classroom_recordings[each.key]
  id       = "projects/millsmess/topics/classroom.mme.${each.key}.recordings"
}
import {
  for_each = local.recording_regions
  to       = google_pubsub_topic_iam_member.classroom_recordings[each.key]
  id       = "projects/millsmess/topics/classroom.mme.${each.key}.recordings roles/pubsub.publisher serviceAccount:classroom-engine@millsmess.iam.gserviceaccount.com"
}
