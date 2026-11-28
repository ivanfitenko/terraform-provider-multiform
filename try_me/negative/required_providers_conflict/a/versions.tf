# TEST: differs from ../b/versions.tf -> "Conflicting required providers
# configuration" (exact match is required, no constraint intersection)
terraform {
  required_providers {
    random = {
      source  = "hashicorp/random"
      version = "= 3.9.1"
    }
  }
}
