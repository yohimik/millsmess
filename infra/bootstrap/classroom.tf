# Classroom has its own release grants. The two existing games keep their policies.
locals {
  classroom_zones = { us = "us-central1-a", eu = "europe-west1-b" }
}

resource "google_project_iam_member" "classroom_vm" {
  project = "millsmess"
  member  = local.member
  role    = google_project_iam_custom_role.create_game_vm.name
  condition {
    title = "classroom-regional-vms"
    expression = join(" || ", [for id, zone in local.classroom_zones :
      "resource.name.startsWith('projects/millsmess/zones/${zone}/instances/classroom-${id}-')"
    ])
  }
}

resource "google_project_iam_member" "classroom_boot" {
  project = "millsmess"
  member  = local.member
  role    = google_project_iam_custom_role.arena_boot.name
  condition {
    title = "classroom-regional-boot-resources"
    expression = join(" || ", flatten([for id, zone in local.classroom_zones : [
      for kind in ["instances", "disks"] :
      "resource.name.startsWith('projects/millsmess/zones/${zone}/${kind}/classroom-${id}-')"
    ]]))
  }
}

resource "google_project_iam_member" "classroom_engine" {
  project = "millsmess"
  member  = local.member
  role    = google_project_iam_custom_role.rollout.name
  condition {
    title = "classroom-engine-rollouts"
    expression = join(" || ", concat(["resource.name.extract('/global/instanceTemplates/{name}').startsWith('classroom-')"], flatten([
      for id, zone in local.classroom_zones : [
        for suffix in ["", "-2"] :
        "resource.name.endsWith('/zones/${zone}/instanceGroupManagers/classroom-${id}${suffix}')"
      ]
    ])))
  }
}

resource "google_cloud_run_v2_service_iam_member" "classroom" {
  for_each = {
    classroom-notary       = "us-central1"
    classroom-inspector    = "us-central1"
    classroom-inspector-eu = "europe-west1"
    classroom-socket-us    = "us-central1"
    classroom-socket-eu    = "europe-west1"
  }
  name     = each.key
  location = each.value
  role     = google_project_iam_custom_role.rollout.name
  member   = local.member
}

resource "google_service_account_iam_member" "classroom_runtime" {
  for_each           = toset(["engine", "inspector", "socket", "notary"])
  service_account_id = "projects/millsmess/serviceAccounts/classroom-${each.key}@millsmess.iam.gserviceaccount.com"
  role               = "roles/iam.serviceAccountUser"
  member             = local.member
}
resource "google_artifact_registry_repository_iam_member" "classroom_images" {
  location   = "us-central1"
  repository = "classroom"
  role       = "roles/artifactregistry.writer"
  member     = local.member
}
resource "google_storage_bucket_iam_member" "classroom_site" {
  bucket = "millsmess-classroom-client"
  role   = "roles/storage.objectAdmin"
  member = local.member
}
resource "google_storage_bucket_iam_member" "classroom_state" {
  bucket = "millsmess-stare-tfstate"
  role   = "roles/storage.objectAdmin"
  member = local.member
  condition {
    title      = "classroom-state-only"
    expression = "resource.name.startsWith('projects/_/buckets/millsmess-stare-tfstate/objects/classroom/')"
  }
}
