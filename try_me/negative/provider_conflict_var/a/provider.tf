# TEST: textually identical to ../b/provider.tf, different resolved value
variable "region" {
}

provider "aws" {
  region = var.region
}
