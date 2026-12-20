# In-database grants. IAM database users start with login and nothing else, so
# these are what make the two roles useful and keep them separate:
#
#   migrator  may create objects in schema public -> it owns every table
#   app       gets DML on whatever the migrator creates, and nothing else
#
# Terraform connects with the Cloud SQL connector as an IAM database user
# (db_admin_user) by impersonating db_admin_service_account: still no password.
# The machine running Terraform needs a network path to the instance.

provider "postgresql" {
  scheme    = "gcppostgres"
  host      = data.google_sql_database_instance.this.connection_name
  port      = 5432
  username  = var.db_admin_user
  superuser = false

  gcp_iam_impersonate_service_account = var.db_admin_service_account
}

resource "postgresql_grant" "connect" {
  for_each    = var.manage_grants ? { app = local.app_db_user, migrator = local.migrator_db_user } : {}
  database    = google_sql_database.this.name
  role        = each.value
  object_type = "database"
  privileges  = ["CONNECT"]

  depends_on = [google_sql_user.app, google_sql_user.migrator]
}

resource "postgresql_grant" "migrator_schema" {
  count       = var.manage_grants ? 1 : 0
  database    = google_sql_database.this.name
  role        = local.migrator_db_user
  schema      = "public"
  object_type = "schema"
  privileges  = ["USAGE", "CREATE"]

  depends_on = [google_sql_user.migrator]
}

resource "postgresql_grant" "app_schema" {
  count       = var.manage_grants ? 1 : 0
  database    = google_sql_database.this.name
  role        = local.app_db_user
  schema      = "public"
  object_type = "schema"
  privileges  = ["USAGE"]

  depends_on = [google_sql_user.app]
}

# Applies to tables and sequences the migrator creates from now on.
resource "postgresql_default_privileges" "app_tables" {
  count       = var.manage_grants ? 1 : 0
  database    = google_sql_database.this.name
  role        = local.app_db_user
  owner       = local.migrator_db_user
  schema      = "public"
  object_type = "table"
  privileges  = ["SELECT", "INSERT", "UPDATE", "DELETE"]

  depends_on = [google_sql_user.app, google_sql_user.migrator]
}

resource "postgresql_default_privileges" "app_sequences" {
  count       = var.manage_grants ? 1 : 0
  database    = google_sql_database.this.name
  role        = local.app_db_user
  owner       = local.migrator_db_user
  schema      = "public"
  object_type = "sequence"
  privileges  = ["USAGE", "SELECT"]

  depends_on = [google_sql_user.app, google_sql_user.migrator]
}
