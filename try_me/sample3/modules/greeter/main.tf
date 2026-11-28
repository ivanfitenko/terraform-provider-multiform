# TEST: local module living under a folded directory (see ../../main.tf)
variable "greeting" {
  type = string
}

resource "null_resource" "greet" {
  triggers = {
    greeting = var.greeting
  }
}

output "message" {
  value = "${var.greeting} from the module"
}
