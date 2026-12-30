# Only loaded in the temporary import directory. Record the live dependencies
# before planning replacements. A separate check rejects any cloud changes.
resource "google_compute_instance_template" "engine" {
  lifecycle { ignore_changes = all }
}
resource "google_compute_instance_group_manager" "engine" {
  lifecycle { ignore_changes = all }
}
resource "google_cloud_run_v2_service" "inspector" {
  lifecycle { ignore_changes = all }
}
resource "google_cloud_run_v2_service" "notary" {
  lifecycle { ignore_changes = all }
}
resource "google_cloud_run_v2_service" "socket" {
  lifecycle { ignore_changes = all }
}
