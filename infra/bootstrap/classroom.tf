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
