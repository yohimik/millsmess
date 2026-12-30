# The administrator provisions recording storage and wrapping keys. The CI
# release account can read public keys but cannot decrypt recording objects.
locals {
  recording_regions = { us = "us-central1", eu = "europe-west1" }
}

resource "google_storage_bucket" "classroom_recordings" {
  for_each                    = local.recording_regions
  name                        = "millsmess-classroom-recordings-${each.key}"
  location                    = each.value
  uniform_bucket_level_access = true
  public_access_prevention    = "enforced"
  soft_delete_policy { retention_duration_seconds = 0 }
  lifecycle { prevent_destroy = true }
  lifecycle_rule {
    action { type = "Delete" }
    condition {
      age            = 7
      matches_suffix = [".mp4"]
    }
  }
  lifecycle_rule {
    action { type = "Delete" }
    condition { age = 30 }
  }
}

# Conditional creates require no overwrite or delete access. Engine reads an
# existing key only to compare ciphertext after an ambiguous upload result.
resource "google_project_iam_custom_role" "classroom_archive_writer" {
  role_id     = "classroomArchiveWriter"
  title       = "Create classroom recordings and verify retries"
  permissions = ["storage.objects.create", "storage.objects.get"]
}

resource "google_storage_bucket_iam_member" "classroom_archive_writer" {
  for_each = google_storage_bucket.classroom_recordings
  bucket   = each.value.name
  role     = google_project_iam_custom_role.classroom_archive_writer.name
  member   = "serviceAccount:classroom-engine@millsmess.iam.gserviceaccount.com"
}

resource "google_project_service" "classroom_kms" {
  service            = "cloudkms.googleapis.com"
  disable_on_destroy = false
}

resource "google_kms_key_ring" "classroom" {
  for_each   = local.recording_regions
  name       = "classroom-recordings"
  location   = each.value
  depends_on = [google_project_service.classroom_kms]
}

resource "google_kms_crypto_key" "classroom" {
  for_each = google_kms_key_ring.classroom
  name     = "archive"
  key_ring = each.value.id
  purpose  = "ASYMMETRIC_DECRYPT"
  version_template {
    algorithm = "RSA_DECRYPT_OAEP_3072_SHA256"
  }
  lifecycle { prevent_destroy = true }
}

resource "google_project_iam_custom_role" "classroom_public_key" {
  role_id     = "classroomArchivePublicKey"
  title       = "Read classroom recording public key versions"
  permissions = ["cloudkms.cryptoKeys.get", "cloudkms.cryptoKeyVersions.get", "cloudkms.cryptoKeyVersions.viewPublicKey"]
  depends_on  = [google_project_service.classroom_kms]
}

resource "google_kms_crypto_key_iam_member" "classroom_public_key" {
  for_each      = google_kms_crypto_key.classroom
  crypto_key_id = each.value.id
  role          = google_project_iam_custom_role.classroom_public_key.name
  member        = local.member
}

# API consumers own their subscriptions. Topic retention allows a future
# subscription to seek back to recent completions without running a listener.
resource "google_pubsub_topic" "classroom_recordings" {
  for_each                   = local.recording_regions
  name                       = "classroom.mme.${each.key}.recordings"
  message_retention_duration = "86400s"
  message_storage_policy {
    allowed_persistence_regions = [each.value]
  }
}

resource "google_pubsub_topic_iam_member" "classroom_recordings" {
  for_each = google_pubsub_topic.classroom_recordings
  topic    = each.value.name
  role     = "roles/pubsub.publisher"
  member   = "serviceAccount:classroom-engine@millsmess.iam.gserviceaccount.com"
}
