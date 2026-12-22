# Runs without an AWS account: the provider is mocked.
mock_provider "aws" {}

variables {
  account_id  = "123456789012"
  alert_email = "owner@example.com"
}

run "state_bucket_is_private_and_recoverable" {
  command = plan

  assert {
    condition     = aws_s3_bucket.state.bucket == "car-booking-tfstate-123456789012"
    error_message = "unexpected bucket name"
  }

  assert {
    condition = alltrue([
      aws_s3_bucket_public_access_block.state.block_public_acls,
      aws_s3_bucket_public_access_block.state.block_public_policy,
      aws_s3_bucket_public_access_block.state.ignore_public_acls,
      aws_s3_bucket_public_access_block.state.restrict_public_buckets,
    ])
    error_message = "every public access block must be on"
  }

  assert {
    condition     = aws_s3_bucket_versioning.state.versioning_configuration[0].status == "Enabled"
    error_message = "state must be versioned"
  }
}

run "budget_alerts_before_the_limit" {
  command = plan

  assert {
    condition     = aws_budgets_budget.monthly.limit_amount == "60"
    error_message = "default budget is 60 USD"
  }

  assert {
    condition = toset([
      for n in aws_budgets_budget.monthly.notification : "${n.notification_type}-${n.threshold}"
    ]) == toset(["ACTUAL-50", "ACTUAL-80", "ACTUAL-100", "FORECASTED-100"])
    error_message = "alerts must fire at 50/80/100 % actual and 100 % forecast"
  }

  assert {
    condition     = aws_budgets_budget.monthly.cost_types[0].include_credit == false
    error_message = "credits must not hide the real cost"
  }
}

run "rejects_a_malformed_account_id" {
  command = plan

  variables {
    account_id = "1234"
  }

  expect_failures = [var.account_id]
}
