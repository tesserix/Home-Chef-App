variable "initialize_database" {
  description = "One-time approved initial creation via the operator's private SSM tunnel."
  type        = bool
  default     = false
}

resource "terraform_data" "bootstrap" {
  count = var.initialize_database ? 1 : 0
  input = aws_secretsmanager_secret.runtime.arn
  provisioner "local-exec" {
    command = "python3 ${path.module}/bootstrap.py"
  }

}
