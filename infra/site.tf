resource "google_storage_bucket" "site" {
  name                        = "${var.project_id}-stare-client"
  location                    = "US"
  uniform_bucket_level_access = true
  website {
    main_page_suffix = "index.html"
    not_found_page   = "index.html"
  }
}
resource "google_storage_bucket_iam_member" "public" {
  bucket = google_storage_bucket.site.name
  role   = "roles/storage.objectViewer"
  member = "allUsers"
}
resource "google_cloud_run_domain_mapping" "site" {
  location = local.regions[var.default_region].region
  name     = local.domain
  lifecycle { ignore_changes = [spec[0].certificate_mode] }
  metadata { namespace = var.project_id }
  spec { route_name = google_cloud_run_v2_service.inspector[var.default_region].name }
}
resource "google_dns_record_set" "site" {
  name         = "${local.domain}."
  type         = "CNAME"
  ttl          = 300
  managed_zone = "millsmess-dev"
  rrdatas      = ["ghs.googlehosted.com."]
}
