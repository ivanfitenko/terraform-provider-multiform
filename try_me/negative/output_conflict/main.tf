# TEST: root of a case that must be REJECTED - see ../run.sh
# a/ and b/ declare output "shared" with different values
terraform {
  required_version = ">= 1.14.0"
}
