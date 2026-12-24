# The protected hosted bootstrap cannot read shared production state.
# Adopt these resources on the next full production reconciliation.
import {
  to = aws_cloudwatch_log_group.ocr
  id = "/fe3dr/production/document-ocr"
}
import {
  to = aws_iam_role.ocr
  id = "fe3dr-production-document-ocr"
}
import {
  to = aws_iam_role_policy.ocr
  id = "fe3dr-production-document-ocr:fe3dr-ocr-logs"
}
import {
  to = aws_lambda_function.ocr
  id = "fe3dr-production-document-ocr"
}
import {
  to = aws_iam_role_policy.invoke_ocr
  id = "fe3dr-production-runtime:fe3dr-invoke-ocr"
}
