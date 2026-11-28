# TEST: differs from ../a/outputs.tf -> output conflict
output "shared" {
  value = "from b"
}
