terraform {
  required_version = ">= 1.12"
  backend "local" {}
  required_providers {
    google = {
      source  = "hashicorp/google"
      version = "~> 6.0"
    }
  }
}

variable "project_id" { type = string }
provider "google" {
  # Import leaves existing labels unmanaged. Adding an attribution label
  # again would force replacement of the live Cloud Run domain mapping.
  add_terraform_attribution_label = false
  project                         = var.project_id
  region                          = "us-central1"
}
