# App-level provisioning for a service built from demo-go-app. Today that is
# its database access, using IAM authentication only: no database passwords are
# created, stored or rotated. Buckets, Pub/Sub and other resources the service
# owns belong here too.
#
#   platform (not here)   Cloud SQL instance, network, cloudsql.iam_authentication=on
#   this module           database, two IAM database users, grants, Workload Identity
#
# Two identities per service:
#   <service>-migrator   owns the schema; used only by the migration Job
#   <service>-app        runtime; data access only

locals {
  instance_project = coalesce(var.sql_instance_project_id, var.project_id)
  database_name    = coalesce(var.database_name, replace(var.service_name, "-", "_"))

  # Cloud SQL for PostgreSQL names a service-account database user after the
  # account email without the ".gserviceaccount.com" suffix.
  app_db_user      = trimsuffix(google_service_account.app.email, ".gserviceaccount.com")
  migrator_db_user = trimsuffix(google_service_account.migrator.email, ".gserviceaccount.com")

  workload_identity_pool = "${var.project_id}.svc.id.goog"
}

data "google_sql_database_instance" "this" {
  project = local.instance_project
  name    = var.sql_instance_name
}

locals {
  iam_auth_enabled = anytrue([
    for flag in data.google_sql_database_instance.this.settings[0].database_flags :
    flag.name == "cloudsql.iam_authentication" && flag.value == "on"
  ])
}

# ---------------------------------------------------------------- identities

resource "google_service_account" "app" {
  project      = var.project_id
  account_id   = "${var.service_name}-app"
  display_name = "${var.service_name} runtime"
}

resource "google_service_account" "migrator" {
  project      = var.project_id
  account_id   = "${var.service_name}-migrator"
  display_name = "${var.service_name} schema migrations"
}

# Pods act as these accounts through GKE Workload Identity: no keys, no secrets.
resource "google_service_account_iam_member" "app_workload_identity" {
  service_account_id = google_service_account.app.name
  role               = "roles/iam.workloadIdentityUser"
  member             = "serviceAccount:${local.workload_identity_pool}[${var.kubernetes_namespace}/${var.app_kubernetes_service_account}]"
}

resource "google_service_account_iam_member" "migrator_workload_identity" {
  service_account_id = google_service_account.migrator.name
  role               = "roles/iam.workloadIdentityUser"
  member             = "serviceAccount:${local.workload_identity_pool}[${var.kubernetes_namespace}/${var.migrator_kubernetes_service_account}]"
}

# cloudsql.client lets the Auth Proxy connect; cloudsql.instanceUser lets the
# account log in with IAM database authentication. Both are granted on the
# project, so by default an IAM condition narrows them to this one instance:
# otherwise the service could connect to every Cloud SQL instance in the project.
locals {
  instance_condition = var.scope_iam_to_instance ? {
    title       = "only-${var.sql_instance_name}"
    description = "Limits the grant to the ${var.sql_instance_name} Cloud SQL instance."
    expression  = "resource.type == \"sqladmin.googleapis.com/Instance\" && resource.name == \"projects/${local.instance_project}/instances/${var.sql_instance_name}\""
  } : null
}

resource "google_project_iam_member" "cloudsql_client" {
  for_each = {
    app      = google_service_account.app.email
    migrator = google_service_account.migrator.email
  }
  project = local.instance_project
  role    = "roles/cloudsql.client"
  member  = "serviceAccount:${each.value}"

  dynamic "condition" {
    for_each = local.instance_condition == null ? [] : [local.instance_condition]
    content {
      title       = condition.value.title
      description = condition.value.description
      expression  = condition.value.expression
    }
  }
}

resource "google_project_iam_member" "cloudsql_instance_user" {
  for_each = {
    app      = google_service_account.app.email
    migrator = google_service_account.migrator.email
  }
  project = local.instance_project
  role    = "roles/cloudsql.instanceUser"
  member  = "serviceAccount:${each.value}"

  dynamic "condition" {
    for_each = local.instance_condition == null ? [] : [local.instance_condition]
    content {
      title       = condition.value.title
      description = condition.value.description
      expression  = condition.value.expression
    }
  }
}

# ------------------------------------------------------------------ database

resource "google_sql_database" "this" {
  project  = local.instance_project
  instance = data.google_sql_database_instance.this.name
  name     = local.database_name

  # Removing this resource from Terraform (or running destroy) must never drop
  # the service's data. ABANDON forgets the database and leaves it in place;
  # deleting it is then a deliberate, manual act.
  deletion_policy = "ABANDON"
}

resource "google_sql_user" "app" {
  project  = local.instance_project
  instance = data.google_sql_database_instance.this.name
  name     = local.app_db_user
  type     = "CLOUD_IAM_SERVICE_ACCOUNT"

  lifecycle {
    precondition {
      condition     = local.iam_auth_enabled
      error_message = "The Cloud SQL instance must have the database flag cloudsql.iam_authentication=on (set it in the platform's Terraform)."
    }
  }
}

resource "google_sql_user" "migrator" {
  project  = local.instance_project
  instance = data.google_sql_database_instance.this.name
  name     = local.migrator_db_user
  type     = "CLOUD_IAM_SERVICE_ACCOUNT"

  lifecycle {
    precondition {
      condition     = local.iam_auth_enabled
      error_message = "The Cloud SQL instance must have the database flag cloudsql.iam_authentication=on (set it in the platform's Terraform)."
    }
  }
}
