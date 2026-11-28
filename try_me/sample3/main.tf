# Main Terraform configuration
# Read sample1 state as a data source
# TEST: dependency resolution, unreferenced case - pruned with nothing spliced
# in, since (unlike sample2) nothing here reads its outputs
data "terraform_remote_state" "sample1" {
  backend = "local"

  config = {
    path = "../sample1/terraform.tfstate"
  }
}

# TEST: local value referencing sample3's own namespaced "region" variable
locals {
  variable_test = var.region
}

# TEST: plain folded resource, unrelated to dedup
resource "null_resource" "sample_command" {
  provisioner "local-exec" {
    command = "echo ok"
  }
}

# TEST: identical to sample2's data "external" "shared_hello" -> must dedupe
data "external" "shared_hello" {
  program = ["sh", "-c", "echo '{\"hello\": \"world\"}'"]
}

# TEST: relative local module source must resolve against THIS directory
# (not the root), and the module's resources must stay attributed to sample3
# when per-directory state is split; "greeting" comes from extra.auto.tfvars
module "greeter" {
  source   = "./modules/greeter"
  greeting = var.greeting
}
