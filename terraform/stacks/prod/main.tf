# prod: one instance of modules/app-provisioning. Values are written here, not in
# variables or tfvars files; to change prod, edit this file.

terraform {
  required_version = ">= 1.6"

  required_providers {
    google = {
      source  = "hashicorp/google"
      version = "~> 8.12"
    }
    postgresql = {
      source  = "cyrilgdn/postgresql"
      version = "~> 1.25"
    }
  }

  # One state per service per environment.
  backend "gcs" {
    bucket = "my-org-terraform-state"
    prefix = "demo-go-app/prod"
  }
}

# Grants are applied as the platform's db-admin IAM user, impersonated through
# its service account: no password. Unused when manage_grants is false.
provider "postgresql" {
  scheme    = "gcppostgres"
  host      = module.app-provisioning.instance_connection_name
  port      = 5432
  username  = "platform-db-admin@my-project-prod.iam"
  superuser = false

  gcp_iam_impersonate_service_account = "platform-db-admin@my-project-prod.iam.gserviceaccount.com"
}

module "app-provisioning" {
  source = "../../modules/app-provisioning"

  project_id        = "my-project-prod"
  service_name      = "demo-go-app"
  sql_instance_name = "shared-postgres"

  kubernetes_namespace                = "demo-go-app"
  app_kubernetes_service_account      = "demo-go-app"
  migrator_kubernetes_service_account = "demo-go-app-migrator"
}

# Values for the chart (see charts/demo-go-app/ci/cloudsql-iam-values.yaml).
# None is a secret: there is no password.
output "app_service_account_email" {
  value = module.app-provisioning.app_service_account_email
}

output "migrator_service_account_email" {
  value = module.app-provisioning.migrator_service_account_email
}

output "instance_connection_name" {
  value = module.app-provisioning.instance_connection_name
}

output "database_url" {
  value = module.app-provisioning.database_url
}

output "migrate_database_url" {
  value = module.app-provisioning.migrate_database_url
}
