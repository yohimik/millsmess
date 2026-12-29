# Admin-only identity bootstrap. The release identity cannot write this state.
terraform {
  backend "gcs" {
    bucket = "millsmess-stare-tfstate"
    prefix = "github-release"
  }
  required_providers {
    google = { source = "hashicorp/google", version = "~> 6.0" }
  }
}

provider "google" {
  project = "millsmess"
}

resource "google_iam_workload_identity_pool" "release" {
  workload_identity_pool_id = "stare-release"
  display_name              = "Mills Mess GitHub release"
}

resource "google_iam_workload_identity_pool_provider" "github" {
  workload_identity_pool_id          = google_iam_workload_identity_pool.release.workload_identity_pool_id
  workload_identity_pool_provider_id = "github"
  attribute_mapping = {
    "google.subject"          = "assertion.sub"
    "attribute.repository_id" = "assertion.repository_id"
  }
  attribute_condition = join(" && ", [
    "assertion.repository_id == '1361488944'",
    "assertion.repository_owner_id == '19752295'",
    "assertion.ref == 'refs/heads/main'",
    "assertion.event_name == 'workflow_dispatch'",
    "assertion.workflow_ref == 'yohimik/millsmess/.github/workflows/release.yml@refs/heads/main'",
  ])
  oidc { issuer_uri = "https://token.actions.githubusercontent.com" }
}

resource "google_service_account" "release" {
  account_id   = "stare-releaser"
  display_name = "GitHub Actions game release"
}

locals {
  member = "serviceAccount:${google_service_account.release.email}"
}

resource "google_service_account_iam_member" "federation" {
  service_account_id = google_service_account.release.name
  role               = "roles/iam.workloadIdentityUser"
  member             = "principalSet://iam.googleapis.com/${google_iam_workload_identity_pool.release.name}/attribute.repository_id/1361488944"
  depends_on         = [google_iam_workload_identity_pool_provider.github]
}

resource "google_project_iam_custom_role" "deploy" {
  role_id = "stareDeploy"
  title   = "Read game deployment configuration"
  permissions = [
    "artifactregistry.repositories.get", "artifactregistry.repositories.getIamPolicy",
    "compute.addresses.get", "compute.backendBuckets.get", "compute.backendServices.get",
    "compute.firewalls.get", "compute.globalAddresses.get", "compute.globalForwardingRules.get",
    "compute.instanceTemplates.get", "compute.instanceTemplates.create", "compute.instanceTemplates.useReadOnly",
    "compute.instanceGroupManagers.get", "compute.globalOperations.get",
    "compute.subnetworks.useExternalIp", "run.domainmappings.get", "secretmanager.secrets.getIamPolicy",
    "resourcemanager.projects.getIamPolicy",
    "compute.networks.get", "compute.networks.use", "compute.subnetworks.get", "compute.subnetworks.use",
    "compute.regionNetworkEndpointGroups.get", "compute.sslCertificates.get",
    "compute.targetHttpsProxies.get", "compute.urlMaps.get", "compute.zoneOperations.get",
    "compute.projects.get", "compute.disks.get", "compute.zones.get",
    "dns.resourceRecordSets.list", "dns.resourceRecordSets.get", "dns.managedZones.get",
    "iam.roles.get", "iam.serviceAccounts.get",
    "pubsub.topics.get", "pubsub.topics.getIamPolicy", "pubsub.subscriptions.get", "pubsub.subscriptions.getIamPolicy",
    "resourcemanager.projects.get", "run.services.get", "run.services.getIamPolicy",
    "run.operations.get", "run.revisions.get", "serviceusage.services.use",
    "storage.buckets.get", "storage.buckets.getIamPolicy", "storage.objects.list"
  ]
}

resource "google_project_iam_member" "deploy" {
  project = "millsmess"
  role    = google_project_iam_custom_role.deploy.name
  member  = local.member
}

resource "google_project_iam_custom_role" "rollout" {
  role_id     = "stareRollout"
  title       = "Deploy game images"
  permissions = ["run.services.update", "compute.instanceGroupManagers.update", "compute.instanceTemplates.delete"]
}
# Compute checks the proposed VM name even when a group has zero instances.
# Keep creation separate from permissions on templates and Cloud Run services.
resource "google_project_iam_custom_role" "create_game_vm" {
  role_id     = "millsmessGameVMCreate"
  title       = "Create regional game VMs"
  permissions = ["compute.instances.create"]
}

resource "google_project_iam_member" "create_game_vm" {
  project = "millsmess"
  role    = google_project_iam_custom_role.create_game_vm.name
  member  = local.member
  condition {
    title = "regional-game-vm-names"
    expression = join(" || ", [
      for prefix in [
        "us-central1-a/instances/arena-us-",
        "us-central1-a/instances/stare-us-",
        "europe-west1-b/instances/arena-eu-",
        "europe-west1-b/instances/stare-eu-",
      ] : "resource.name.startsWith('projects/millsmess/zones/${prefix}')"
    ])
  }
}

# Compute validates both a prospective VM and its boot disk during a rollout.
# Retain the original role ID. Each game has a separate conditional binding.
resource "google_project_iam_custom_role" "arena_boot" {
  role_id = "millsmessArenaBoot"
  title   = "Configure regional Arena VMs and create their boot disks"
  permissions = [
    "compute.disks.create",
    "compute.instances.setLabels",
    "compute.instances.setMetadata",
    "compute.instances.setTags",
  ]
}

resource "google_project_iam_member" "arena_boot" {
  project = "millsmess"
  role    = google_project_iam_custom_role.arena_boot.name
  member  = local.member
  condition {
    title = "arena-regional-boot-resources"
    expression = join(" || ", [
      for prefix in [
        "us-central1-a/instances/arena-us-",
        "us-central1-a/disks/arena-us-",
        "europe-west1-b/instances/arena-eu-",
        "europe-west1-b/disks/arena-eu-",
      ] : "resource.name.startsWith('projects/millsmess/zones/${prefix}')"
    ])
  }
}

resource "google_project_iam_member" "stare_boot" {
  project = "millsmess"
  role    = google_project_iam_custom_role.arena_boot.name
  member  = local.member
  condition {
    title = "stare-regional-boot-resources"
    expression = join(" || ", [
      for prefix in [
        "us-central1-a/instances/stare-us-",
        "us-central1-a/disks/stare-us-",
        "europe-west1-b/instances/stare-eu-",
        "europe-west1-b/disks/stare-eu-",
      ] : "resource.name.startsWith('projects/millsmess/zones/${prefix}')"
    ])
  }
}

resource "google_project_iam_member" "engine" {
  project = "millsmess"
  role    = google_project_iam_custom_role.rollout.name
  member  = local.member
  condition {
    title      = "game-engine-rollouts"
    expression = "resource.name.endsWith('/zones/us-central1-a/instanceGroupManagers/stare-us') || resource.name.endsWith('/zones/europe-west1-b/instanceGroupManagers/stare-eu') || resource.name.extract('/global/instanceTemplates/{name}').startsWith('stare-')"
  }
}

resource "google_project_iam_member" "arena_engine" {
  project = "millsmess"
  role    = google_project_iam_custom_role.rollout.name
  member  = local.member
  condition {
    title      = "arena-engine-rollouts"
    expression = "resource.name.endsWith('/zones/us-central1-a/instanceGroupManagers/arena-us') || resource.name.endsWith('/zones/europe-west1-b/instanceGroupManagers/arena-eu') || resource.name.extract('/global/instanceTemplates/{name}').startsWith('arena-')"
  }
}

resource "google_cloud_run_v2_service_iam_member" "runtime" {
  for_each = { arena-notary = "us-central1", arena-inspector = "us-central1", arena-inspector-eu = "europe-west1", arena-socket-us = "us-central1", arena-socket-eu = "europe-west1", stare-notary = "us-central1", stare-inspector = "us-central1", stare-inspector-eu = "europe-west1", stare-socket-us = "us-central1", stare-socket-eu = "europe-west1" }
  name     = each.key
  location = each.value
  role     = google_project_iam_custom_role.rollout.name
  member   = local.member
}

resource "google_service_account_iam_member" "act_as" {
  for_each           = toset(["engine", "inspector", "socket", "notary"])
  service_account_id = "projects/millsmess/serviceAccounts/stare-${each.key}@millsmess.iam.gserviceaccount.com"
  role               = "roles/iam.serviceAccountUser"
  member             = local.member
}

resource "google_artifact_registry_repository_iam_member" "images" {
  location   = "us-central1"
  repository = "stare"
  role       = "roles/artifactregistry.writer"
  member     = local.member
}

resource "google_storage_bucket_iam_member" "site" {
  bucket = "millsmess-stare-client"
  role   = "roles/storage.objectAdmin"
  member = local.member
}

resource "google_service_account_iam_member" "arena_runtime" {
  for_each           = toset(["engine", "inspector", "socket", "notary"])
  service_account_id = "projects/millsmess/serviceAccounts/arena-${each.key}@millsmess.iam.gserviceaccount.com"
  role               = "roles/iam.serviceAccountUser"
  member             = local.member
}
resource "google_artifact_registry_repository_iam_member" "arena_images" {
  location   = "us-central1"
  repository = "arena"
  role       = "roles/artifactregistry.writer"
  member     = local.member
}
resource "google_storage_bucket_iam_member" "arena_site" {
  bucket = "millsmess-arena-client"
  role   = "roles/storage.objectAdmin"
  member = local.member
}
resource "google_storage_bucket_iam_member" "state" {
  bucket = "millsmess-stare-tfstate"
  role   = "roles/storage.objectAdmin"
  member = local.member
  condition {
    title      = "game-state-only"
    expression = "resource.name.startsWith('projects/_/buckets/millsmess-stare-tfstate/objects/staring-contest/')"
  }
}

resource "google_storage_bucket_iam_member" "arena_state" {
  bucket = "millsmess-stare-tfstate"
  role   = "roles/storage.objectAdmin"
  member = local.member
  condition {
    title      = "arena-state-only"
    expression = "resource.name.startsWith('projects/_/buckets/millsmess-stare-tfstate/objects/arena/')"
  }
}

output "provider_name" { value = google_iam_workload_identity_pool_provider.github.name }
output "account" { value = google_service_account.release.email }

# Runtime-only enrollment objects. No Swarm token is stored in Terraform,
# VM metadata, release artifacts or any game's public website bucket.
resource "google_storage_bucket" "swarm" {
  for_each                    = toset(["arena", "stare", "classroom"])
  project                     = "millsmess"
  name                        = "millsmess-${each.key}-swarm"
  location                    = "US"
  uniform_bucket_level_access = true
  public_access_prevention    = "enforced"
  soft_delete_policy { retention_duration_seconds = 0 }
}
resource "google_storage_bucket_iam_member" "swarm" {
  for_each = google_storage_bucket.swarm
  bucket   = each.value.name
  role     = "roles/storage.objectUser"
  member   = "serviceAccount:${each.key}-engine@millsmess.iam.gserviceaccount.com"
}
resource "google_project_iam_member" "worker_rollouts" {
  project = "millsmess"
  member  = local.member
  role    = google_project_iam_custom_role.rollout.name
  condition {
    title = "regional-engine-worker-rollouts"
    expression = join(" || ", flatten([for game in ["arena", "stare"] : [
      for id, zone in { us = "us-central1-a", eu = "europe-west1-b" } :
      "resource.name.endsWith('/zones/${zone}/instanceGroupManagers/${game}-${id}-2')"
    ]]))
  }
}
