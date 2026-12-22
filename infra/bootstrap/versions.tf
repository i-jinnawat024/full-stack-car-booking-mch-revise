terraform {
  required_version = "~> 1.17"

  required_providers {
    aws = {
      source  = "hashicorp/aws"
      version = "~> 6.0"
    }
  }
}

provider "aws" {
  region = var.region

  # Refuse to run against any other account, whichever AWS profile happens to be active.
  allowed_account_ids = [var.account_id]

  default_tags {
    tags = {
      Project   = "car-booking"
      Stack     = "bootstrap"
      ManagedBy = "terraform"
    }
  }
}
