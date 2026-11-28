# TEST: root of a case that must be REJECTED - see ../run.sh
# a/ and b/ declare provider "aws" with different literal regions
terraform {
  required_version = ">= 1.14.0"
}
