# TEST: root of a case that must be REJECTED - see ../run.sh
# a/ and b/ declare the SAME provider "aws" text (var.region) but their
# per-directory tfvars give it different values, so only evaluation (not a
# textual comparison) can tell them apart
terraform {
  required_version = ">= 1.14.0"
}
