# None of these is a secret: with IAM authentication there is no password to leak.

output "app_service_account_email" {
  description = "Annotate the chart's ServiceAccount with this (serviceAccount.annotations: iam.gke.io/gcp-service-account)."
  value       = google_service_account.app.email
}

output "migrator_service_account_email" {
  description = "Annotate the migration Job's ServiceAccount with this."
  value       = google_service_account.migrator.email
}

output "instance_connection_name" {
  description = "Pass to the Cloud SQL Auth Proxy: <project>:<region>:<instance>."
  value       = data.google_sql_database_instance.this.connection_name
}

# The Auth Proxy (--auto-iam-authn) listens on 127.0.0.1 and supplies the IAM
# token, so the URL carries no password and the service's production policy
# accepts sslmode=disable for a loopback host.
output "database_url" {
  description = "Value for DATABASE_URL."
  value       = "postgres://${urlencode(local.app_db_user)}@127.0.0.1:5432/${google_sql_database.this.name}?sslmode=disable"
}

output "migrate_database_url" {
  description = "Value for MIGRATE_DATABASE_URL (migration Job only)."
  value       = "postgres://${urlencode(local.migrator_db_user)}@127.0.0.1:5432/${google_sql_database.this.name}?sslmode=disable"
}
