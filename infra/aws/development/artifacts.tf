resource "aws_ecr_repository" "application" {
  for_each             = toset(["api", "auth-bff", "edge", "database-bootstrap"])
  name                 = "homechef-development/${each.value}"
  image_tag_mutability = "IMMUTABLE"
  image_scanning_configuration { scan_on_push = true }
  encryption_configuration { encryption_type = "AES256" }
  lifecycle { prevent_destroy = true }
}
resource "aws_ecr_lifecycle_policy" "application" {
  for_each   = aws_ecr_repository.application
  repository = each.value.name
  policy     = jsonencode({ rules = [{ rulePriority = 1, description = "Remove untagged build layers after seven days", selection = { tagStatus = "untagged", countType = "sinceImagePushed", countUnit = "days", countNumber = 7 }, action = { type = "expire" } }] })
}
resource "aws_s3_bucket" "files" {
  for_each = toset(["assets", "documents"])
  bucket   = "homechef-development-${each.value}-${local.account}"
  lifecycle { prevent_destroy = true }
}
resource "aws_s3_bucket_public_access_block" "files" {
  for_each                = aws_s3_bucket.files
  bucket                  = each.value.id
  block_public_acls       = true
  block_public_policy     = true
  ignore_public_acls      = true
  restrict_public_buckets = true
}
resource "aws_s3_bucket_ownership_controls" "files" {
  for_each = aws_s3_bucket.files
  bucket   = each.value.id
  rule { object_ownership = "BucketOwnerEnforced" }
}
resource "aws_s3_bucket_versioning" "files" {
  for_each = aws_s3_bucket.files
  bucket   = each.value.id
  versioning_configuration { status = "Enabled" }
}
resource "aws_s3_bucket_server_side_encryption_configuration" "files" {
  for_each = aws_s3_bucket.files
  bucket   = each.value.id
  rule {
    apply_server_side_encryption_by_default {
      sse_algorithm = "AES256"
    }
  }
}
resource "aws_s3_bucket_policy" "files" {
  for_each = aws_s3_bucket.files
  bucket   = each.value.id
  policy   = jsonencode({ Version = "2012-10-17", Statement = [{ Sid = "RequireTLS", Effect = "Deny", Principal = "*", Action = "s3:*", Resource = [each.value.arn, "${each.value.arn}/*"], Condition = { Bool = { "aws:SecureTransport" = "false" } } }] })
}
resource "aws_secretsmanager_secret" "runtime" {
  name                    = "/homechef/development/runtime"
  description             = "HomeChef-only database credential, BFF HMAC and session encryption key; no production credentials"
  recovery_window_in_days = 30
  lifecycle { prevent_destroy = true }
}
resource "aws_s3_bucket_cors_configuration" "files" {
  for_each = aws_s3_bucket.files
  bucket   = each.value.id
  cors_rule {
    allowed_methods = ["GET", "HEAD"]
    allowed_origins = [for host in local.hosts : "https://${host}"]
    allowed_headers = ["*"]
    expose_headers  = ["ETag", "Content-Length", "Content-Type"]
    max_age_seconds = 300
  }
}
