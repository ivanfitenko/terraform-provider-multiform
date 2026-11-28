# TEST: differs from ../b/outputs.tf -> output conflict
output "shared" {
  value = "from a"
}
