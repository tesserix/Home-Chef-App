variable "ocr_image" {
  description = "Reviewed shared OCR worker digest. Fe3dr supplies only its own invocation role, no result storage."
  type        = string
  default     = null
  validation {
    condition     = var.ocr_image == null || can(regex("^838547582458[.]dkr[.]ecr[.]ap-south-1[.]amazonaws[.]com/roamie-production-api@sha256:[0-9a-f]{64}$", var.ocr_image))
    error_message = "Use the immutable shared OCR build."
  }
}
resource "aws_cloudwatch_log_group" "ocr" {
  count             = var.ocr_image == null ? 0 : 1
  name              = "/fe3dr/production/document-ocr"
  retention_in_days = 7
}
resource "aws_iam_role" "ocr" {
  count = var.ocr_image == null ? 0 : 1
  name  = "fe3dr-production-document-ocr"
  assume_role_policy = jsonencode({ Version = "2012-10-17", Statement = [{
    Effect = "Allow", Action = "sts:AssumeRole", Principal = { Service = "lambda.amazonaws.com" }
  }] })
}
resource "aws_iam_role_policy" "ocr" {
  count = var.ocr_image == null ? 0 : 1
  role  = aws_iam_role.ocr[0].id
  policy = jsonencode({ Version = "2012-10-17", Statement = [{
    Effect   = "Allow"
    Action   = ["logs:CreateLogStream", "logs:PutLogEvents"]
    Resource = "${aws_cloudwatch_log_group.ocr[0].arn}:*"
  }] })
}
resource "aws_lambda_function" "ocr" {
  count                          = var.ocr_image == null ? 0 : 1
  function_name                  = "fe3dr-production-document-ocr"
  package_type                   = "Image"
  image_uri                      = var.ocr_image
  role                           = aws_iam_role.ocr[0].arn
  memory_size                    = 2048
  timeout                        = 12
  reserved_concurrent_executions = 2
  depends_on                     = [aws_iam_role_policy.ocr]
  logging_config {
    log_format = "Text"
    log_group  = aws_cloudwatch_log_group.ocr[0].name
  }
}
resource "aws_iam_role_policy" "invoke_ocr" {
  count = var.ocr_image == null ? 0 : 1
  role  = aws_iam_role.runtime.id
  policy = jsonencode({ Version = "2012-10-17", Statement = [{
    Effect = "Allow", Action = "lambda:InvokeFunction", Resource = aws_lambda_function.ocr[0].arn
  }] })
}
