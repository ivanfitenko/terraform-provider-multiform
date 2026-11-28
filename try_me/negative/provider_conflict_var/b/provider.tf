# TEST: textually identical to ../a/provider.tf, different resolved value
variable "region" {
}

provider "aws" {
  region = var.region
}
