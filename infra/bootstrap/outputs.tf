output "state_bucket" {
  description = "Put this in backend.hcl."
  value       = aws_s3_bucket.state.bucket
}
