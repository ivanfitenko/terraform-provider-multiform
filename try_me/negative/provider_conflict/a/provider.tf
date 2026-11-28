# TEST: differs from ../b/provider.tf -> "Conflicting provider configuration"
provider "aws" {
  region = "us-east-1"
}
