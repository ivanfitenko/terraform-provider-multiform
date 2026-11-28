# Outputs
# TEST: plain output folding (unique names, no dedup/conflict involved)
output "sample1_random_string_result" {
  description = "A randomly generated string"
  value       = random_string.example.result
}

output "sample1_random_id_result" {
  description = "A randomly generated ID in hex format"
  value       = random_id.short_id.hex
}

# TEST: must read "s1-<hex>" - proves terraform.tfvars.json was picked up
output "sample1_prefixed_id" {
  value = "${var.prefix}-${random_id.short_id.hex}"
}
