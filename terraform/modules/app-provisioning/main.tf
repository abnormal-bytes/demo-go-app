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
#
# WHO OWNS WHAT
#   Platform (separate repo)  the Cloud SQL instance, network, instance flags,
#                             the GKE cluster, shared admin identities
#   This service (here)       its database, database users, in-database grants,
#                             service accounts, Workload Identity bindings
#   Deployment (charts/)      the Helm release and the migration Job
# The service layer lives with the service because it changes with it: a new
# service gets its database access in the same pull request, with no ticket to a
# central team. The platform layer stays separate because it is shared and
# high-risk. To share this module across services, move it to a versioned module
# in the platform repo and point `source` at it with a ?ref= tag.
#
# LAYOUT
#   modules/app-provisioning/   reusable: this service's own cloud resources
#   stacks/<env>/main.tf        one environment = one instance of the module, with
#                               its values written in the module block (no
#                               variables.tf, outputs.tf or *.tfvars), its own
#                               remote state (set the gcs bucket) and lock file.
# Apply from CI authenticated by Workload Identity Federation, not a key file.
#
# THE CONTRACT for DEPENDENCIES=postgres, before first deploy
#   1. a database on an instance that already exists, with
#      cloudsql.iam_authentication=on (this module refuses to plan without it)
#   2. two identities (above). One identity for both is fine to start: leave
#      MIGRATE_DATABASE_URL unset and DATABASE_URL is used for both.
#   3. grants: the migrator may CREATE in schema public; the app gets CONNECT,
#      USAGE, and default privileges SELECT, INSERT, UPDATE, DELETE on tables (and
#      USAGE, SELECT on sequences) that the migrator creates
#   4. a network path from the pods and the migration Job to the instance
#   5. encrypted transport (the Auth Proxy, or sslmode=verify-full/verify-ca)
#   6. credentials as env vars: DATABASE_URL and MIGRATE_DATABASE_URL. With IAM
#      authentication they hold no password, so there is nothing to rotate.
#   7. a connection budget: pods x DB_MAX_CONNS plus the Job, under the instance's
#      max_connections
#
# CREDENTIALS: take the first option that works for each caller
#   pods and the migration Job   Workload Identity to a service account that is an
#                                IAM database user; the Auth Proxy
#                                (--auto-iam-authn) supplies short-lived tokens
#   people                       Workforce Identity Federation plus IAM database
#                                authentication through the proxy (confirm the
#                                Cloud SQL version accepts your federated principal)
#   CI/CD                        Workload Identity Federation from the CI OIDC token
#   systems without IAM          short-lived credentials: mutual TLS (cert-manager)
#                                or Vault dynamic secrets
#   last resort                  a static password in Secret Manager on a rotation
#                                schedule; it only reaches the app on restart, so
#                                add a reloader
# Cloud SQL always has a built-in `postgres` admin user: give it a random password
# in Secret Manager, treat it as break-glass, and never use it from the service.
#
# WHAT IT CREATES: the database, two service accounts, their IAM database users,
# the grants and the Workload Identity bindings. The stack outputs database_url,
# migrate_database_url and the service-account emails; charts/demo-go-app/ci/
# cloudsql-iam-values.yaml shows how to feed them to the chart (Auth Proxy sidecar
# on the app pod, a native-sidecar proxy on the migration Job, serviceAccount
# annotations for Workload Identity). The Kubernetes ServiceAccounts must exist
# before the release: the migration Job is a pre-install hook.
#
# SAFEGUARDS (on by default)
#   - the database has deletion_policy = "ABANDON": removing it from Terraform
#     forgets it but never drops the data; deleting is a deliberate manual step
#   - the project-level cloudsql.client and cloudsql.instanceUser grants carry an
#     IAM condition limiting them to this one instance
#     (scope_iam_to_instance = false removes it)
#
# GRANTS BY HAND (manage_grants = false), run once as an admin:
#   GRANT CONNECT ON DATABASE billings TO "billings-app@my-project.iam", "billings-migrator@my-project.iam";
#   GRANT USAGE, CREATE ON SCHEMA public TO "billings-migrator@my-project.iam";
#   GRANT USAGE ON SCHEMA public TO "billings-app@my-project.iam";
#   ALTER DEFAULT PRIVILEGES FOR ROLE "billings-migrator@my-project.iam" IN SCHEMA public
#     GRANT SELECT, INSERT, UPDATE, DELETE ON TABLES TO "billings-app@my-project.iam";
#   ALTER DEFAULT PRIVILEGES FOR ROLE "billings-migrator@my-project.iam" IN SCHEMA public
#     GRANT USAGE, SELECT ON SEQUENCES TO "billings-app@my-project.iam";
# By default the grants are applied with the postgresql provider, connecting
# through the Cloud SQL connector as the platform's db-admin IAM user (the stack's
# provider block), so the machine running Terraform needs a network path to the
# instance.
#
# TESTED: `terraform validate` passes for every stack against the real provider
# schemas, and the chart values render, pass schema validation and install into
# kind with a stand-in for the proxy. This has NEVER been applied to a real GCP
# project and the Auth Proxy with --auto-iam-authn has never run: expect to adjust
# both on first use. The IAM condition expression is written from the
# documentation; if the proxy cannot connect after the first apply, look there
# first. The prod stack is a copy of stg with placeholder values.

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
