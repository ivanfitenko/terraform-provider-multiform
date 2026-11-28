# TEST: differs from ../a/versions.tf -> "Conflicting required providers
# configuration"
terraform {
  required_providers {
    random = {
      source  = "hashicorp/random"
      version = "= 3.8.0"
    }
  }
}
