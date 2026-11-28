# TEST: root of a case that must be REJECTED - see ../run.sh
# a/ and b/ both declare resource null_resource.same; resources are never
# deduplicated (they are real infrastructure), so folding them is an error
terraform {
  required_version = ">= 1.14.0"
}
