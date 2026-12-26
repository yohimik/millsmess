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
resource "google_compute_backend_bucket" "site" {
  name        = "stare-client"
  bucket_name = google_storage_bucket.site.name
}
resource "google_compute_global_address" "site" { name = "stare-site" }
resource "google_dns_record_set" "site" {
  name         = "${local.domain}."
  type         = "A"
  ttl          = 300
  managed_zone = "millsmess-dev"
  rrdatas      = [google_compute_global_address.site.address]
}
resource "google_compute_managed_ssl_certificate" "site" {
  name = "stare-site"
  managed { domains = [local.domain] }
}
resource "google_compute_url_map" "site" {
  name            = "stare"
  default_service = google_compute_backend_bucket.site.id
  host_rule {
    hosts        = [local.domain]
    path_matcher = "game"
  }
  path_matcher {
    name            = "game"
    default_service = google_compute_backend_bucket.site.id
    dynamic "route_rules" {
      for_each = google_compute_backend_service.socket
      content {
        priority = index(keys(google_compute_backend_service.socket), route_rules.key) + 1
        service  = route_rules.value.id
        match_rules { prefix_match = "/${route_rules.key}/" }
        route_action {
          url_rewrite { path_prefix_rewrite = "/" }
        }
      }
    }
    route_rules {
      priority = 3
      service  = google_compute_backend_bucket.site.id
      match_rules { full_path_match = "/eyes.svg" }
      match_rules { full_path_match = "/blink.wasm" }
    }
    # Single-segment room URLs load the app shell. Bundles and vision assets
    # keep their paths and are served directly from the default bucket.
    route_rules {
      priority = 4
      service  = google_compute_backend_bucket.site.id
      match_rules { path_template_match = "/{room=*}" }
      route_action {
        url_rewrite { path_template_rewrite = "/index.html" }
      }
    }
  }
}
resource "google_compute_target_https_proxy" "site" {
  name             = "stare"
  url_map          = google_compute_url_map.site.id
  ssl_certificates = [google_compute_managed_ssl_certificate.site.id]
}
resource "google_compute_global_forwarding_rule" "https" {
  name                  = "stare-https"
  ip_address            = google_compute_global_address.site.address
  port_range            = "443"
  target                = google_compute_target_https_proxy.site.id
  load_balancing_scheme = "EXTERNAL_MANAGED"
}
