terraform {
  required_version = ">= 1.5"
  required_providers {
    helm = {
      source  = "hashicorp/helm"
      version = "~> 2.17"
    }
  }
}

variable "namespace" {
  type    = string
  default = "default"
}
variable "name" {
  type    = string
  default = "keep-it-safe"
}
variable "existing_secret" {
  type    = string
  default = "keep-it-safe-env"
}
variable "private_key_secret" {
  type    = string
  default = ""
}
variable "storage_class" {
  type    = string
  default = ""
}

resource "helm_release" "runner" {
  name      = var.name
  namespace = var.namespace
  chart     = "${path.module}/../../helm/keep-it-safe"
  atomic    = true
  wait      = true
  values = [yamlencode({
    existingSecret   = var.existing_secret
    privateKeySecret = var.private_key_secret
    storageClass     = var.storage_class
  })]
}

output "service" {
  value = "${helm_release.runner.name}.${var.namespace}.svc.cluster.local:3000"
}
