terraform {
  required_version = ">= 1.5.0"

  required_providers {
    random = {
      source  = "hashicorp/random"
      version = "~> 3.6"
    }
    null = {
      source  = "hashicorp/null"
      version = "~> 3.2"
    }
  }
}

variable "pet_prefix" {
  description = "Préfixe du nom généré"
  type        = string
  default     = "demo"
}

variable "pet_length" {
  description = "Nombre de mots du nom généré"
  type        = number
  default     = 2

  validation {
    condition     = var.pet_length >= 1 && var.pet_length <= 5
    error_message = "pet_length doit être compris entre 1 et 5."
  }
}

resource "random_pet" "this" {
  prefix = var.pet_prefix
  length = var.pet_length
}

resource "random_integer" "port" {
  min = 8000
  max = 8999
}

resource "null_resource" "hello" {
  triggers = {
    pet  = random_pet.this.id
    port = random_integer.port.result
  }

  provisioner "local-exec" {
    command = "echo \"Hello ${random_pet.this.id} on port ${random_integer.port.result}\""
  }
}

output "pet_name" {
  value = random_pet.this.id
}

output "port" {
  value = random_integer.port.result
}

output "null_resource_id" {
  value = null_resource.hello.id
}
