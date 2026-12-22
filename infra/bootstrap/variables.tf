variable "account_id" {
  description = "The sandbox AWS account. Terraform stops if the active credentials belong to another account."
  type        = string

  validation {
    condition     = can(regex("^[0-9]{12}$", var.account_id))
    error_message = "account_id must be 12 digits."
  }
}

variable "alert_email" {
  description = "Where budget alerts are sent."
  type        = string

  validation {
    condition     = can(regex("^[^@\\s]+@[^@\\s]+\\.[^@\\s]+$", var.alert_email))
    error_message = "alert_email must be an email address."
  }
}

variable "region" {
  description = "Region of the state bucket."
  type        = string
  default     = "ap-southeast-1"
}

variable "monthly_budget_usd" {
  description = "Monthly budget for the whole account. It only sends alerts; it does not stop anything."
  type        = number
  default     = 60

  validation {
    condition     = var.monthly_budget_usd > 0
    error_message = "monthly_budget_usd must be greater than 0."
  }
}
