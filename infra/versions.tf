terraform {
  required_version = ">= 1.12"
  backend "gcs" { prefix = "staring-contest" }
  required_providers {
    google = {
      source  = "hashicorp/google"
      version = "~> 6.0"
    }
  }
}

variable "project_id" { type = string }
provider "google" {
  project = var.project_id
  region  = "us-central1"
}
