variable "project_id" {
  description = "GCP project that hosts the Cloud SQL instance and this service's service accounts."
  type        = string
}

variable "service_name" {
  description = "Service name; prefixes the service accounts and names the database. Lowercase letters, digits and hyphens."
  type        = string

  validation {
    condition     = can(regex("^[a-z][a-z0-9-]{1,18}[a-z0-9]$", var.service_name))
    error_message = "service_name must be 3-20 characters: lowercase letters, digits and hyphens, starting with a letter (service account IDs are capped at 30 characters)."
  }
}

variable "sql_instance_name" {
  description = "Name of the EXISTING Cloud SQL for PostgreSQL instance (created by the platform team)."
  type        = string
}

variable "sql_instance_project_id" {
  description = "Project of the Cloud SQL instance, if different from project_id."
  type        = string
  default     = null
}

variable "database_name" {
  description = "Database to create for this service. Defaults to the service name with hyphens replaced by underscores."
  type        = string
  default     = null
}

variable "kubernetes_namespace" {
  description = "Namespace the service is deployed to."
  type        = string
}

variable "app_kubernetes_service_account" {
  description = "Kubernetes ServiceAccount used by the running pods (the chart's serviceAccount name)."
  type        = string
}

variable "migrator_kubernetes_service_account" {
  description = "Kubernetes ServiceAccount used by the migration Job (chart value migrations.serviceAccountName). It must already exist at pre-install time."
  type        = string
}

variable "manage_grants" {
  description = "Create the in-database grants with the PostgreSQL provider. Needs network reach to the instance and the stack's postgresql provider to connect as a database admin. Set false to run the SQL in the header of main.tf by hand instead."
  type        = bool
  default     = true
}

variable "scope_iam_to_instance" {
  description = "Restrict the project-level cloudsql.client and cloudsql.instanceUser grants to sql_instance_name with an IAM condition. Turn off only if the condition is not accepted in your organisation."
  type        = bool
  default     = true
}
