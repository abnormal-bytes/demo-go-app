# Provisioning contract

What a service built from this template needs from whoever runs its infrastructure. The service does not create infrastructure: it is handed a connection and a schema to apply.

## Who owns what

| Layer | Owns | Lives in |
| --- | --- | --- |
| **Platform** | The Cloud SQL instance, network, instance flags (`cloudsql.iam_authentication=on`), the GKE cluster, shared admin identities | The platform team's repo |
| **Service** | This service's database, database users, in-database grants, service accounts, Workload Identity bindings | **This repo, `terraform/`** |
| **Deployment** | The Helm release and the migration Job | This repo, `charts/` |

The service layer lives with the service because it changes with it: a new service gets its database access in the same pull request, with no ticket to a central team and no shared repo that every service edits. The platform layer stays separate because it is shared and high-risk.

`terraform/` is laid out as modules and stacks:

```
terraform/
  modules/app-provisioning/   reusable: this service's own cloud resources (variables, outputs and all)
  stacks/dev/                 one environment = one instance of the module: a single main.tf
  stacks/stg/
  stacks/prod/
```

A module is a class; a stack is an instance of it with its values written into the `module` block. Stacks have no `variables.tf`, `outputs.tf` or `*.tfvars` (the last is gitignored), so reading `stacks/stg/main.tf` tells you everything about staging. `app-provisioning` is everything at the application level: today the database, its IAM identities and grants; buckets, Pub/Sub topics and the like belong in the same module. Network, compute and the database instance are platform-controlled and are not in this repo. Each stack has its own remote state (the `gcs` backend block; set the bucket) and its own lock file. Run `terraform apply` from CI authenticated by Workload Identity Federation, not a key file.

To share a module across services, move it to a versioned module in your platform repo and point `source` at it with a `?ref=` tag. If you prefer a repo per service for infrastructure, delete `terraform/`: nothing in the Go code depends on where it lives.

## The contract

For `DEPENDENCIES=postgres` the service needs, before first deploy:

1. **A database** on an instance that already exists.
2. **Two identities:** `<service>-migrator` (owns the schema; used only by the migration Job) and `<service>-app` (runtime; data access only). One identity for both is fine to start: leave `MIGRATE_DATABASE_URL` unset and `DATABASE_URL` is used for both. Splitting later needs no code change.
3. **Grants:** the migrator may `CREATE` in schema `public`; the app gets `CONNECT`, `USAGE` on the schema, and default privileges `SELECT, INSERT, UPDATE, DELETE` on tables (and `USAGE, SELECT` on sequences) the migrator creates.
4. **A network path** from the pods and the migration Job to the instance.
5. **Encrypted transport.** In production the connection is `sslmode=verify-full`, `verify-ca`, or loopback/unix socket to a sidecar that encrypts the hop ([database.md](database.md)).
6. **Credentials as env vars:** `DATABASE_URL`, and `MIGRATE_DATABASE_URL` for the Job. With IAM authentication these contain no password.
7. **A connection budget:** pods x `DB_MAX_CONNS`, plus the Job, under the instance's `max_connections`.

## Credentials: nothing to rotate

Take the first option that works for each caller.

| Caller | Mechanism | Secret to manage |
| --- | --- | --- |
| Service pods on GKE | Workload Identity to a service account that is an IAM database user; the Auth Proxy (`--auto-iam-authn`) supplies short-lived tokens | none |
| Migration Job | The same, with the migrator service account | none |
| People (debugging, support) | Workforce Identity Federation (your IdP) plus IAM database authentication through the proxy | none |
| CI/CD (Terraform, deploys) | Workload Identity Federation from the CI system's OIDC token | none |
| Systems without IAM (self-hosted Postgres, Cassandra) | Short-lived credentials: mutual TLS with cert-manager, or Vault dynamic secrets | owned by the rotation system |
| Last resort | A static password in Secret Manager, synced to a Kubernetes Secret, on a rotation schedule | the password |

Workforce identity is for people, workload identity for software. Whether a given Cloud SQL version accepts a particular federated principal or group as a database user is worth confirming against its current documentation. Cloud SQL always has a built-in `postgres` admin user: give it a random password in Secret Manager, treat it as break-glass, and do not use it from the service. A static password only reaches the app on restart (the URL is read once), so a static-password setup needs a reloader.

## Cloud SQL with IAM authentication

```sh
# edit the values in terraform/stacks/dev/main.tf (project, instance, namespace, db admin)
cd terraform/stacks/dev
terraform init && terraform apply
```

It creates the database, two service accounts, their IAM database users, the grants and the Workload Identity bindings, and outputs `database_url`, `migrate_database_url` and the service-account emails (the stack's `output` blocks sit in `main.tf`). It refuses to plan if the instance lacks `cloudsql.iam_authentication=on`.

Two safeguards are on by default. The database resource has `deletion_policy = "ABANDON"`, so removing it from Terraform (or a `destroy`) forgets the database but never drops the data; deleting it is a deliberate manual step. And the project-level `cloudsql.client` and `cloudsql.instanceUser` grants carry an IAM condition limiting them to this one instance, so the service accounts cannot reach other Cloud SQL instances in the project (`scope_iam_to_instance = false` removes the condition if your organisation does not accept it). Feed the outputs to the chart: `charts/demo-go-app/ci/cloudsql-iam-values.yaml` is a complete example (Auth Proxy sidecar on the app pod, a native-sidecar proxy on the migration Job, `serviceAccount.annotations` for Workload Identity).

- The URLs hold no password, so they go in plain `env`.
- The Kubernetes ServiceAccounts must exist before the release: the migration Job is a pre-install hook and runs before the chart creates its own.
- **Grants** are applied with the `postgresql` Terraform provider, connecting through the Cloud SQL connector as the platform's db-admin IAM user (the stack's `provider "postgresql"` block); the machine running Terraform needs a network path to the instance. Without one, set `manage_grants = false` in the module block and run the equivalent SQL once as an admin:

  ```sql
  GRANT CONNECT ON DATABASE billings TO "billings-app@my-project.iam", "billings-migrator@my-project.iam";
  GRANT USAGE, CREATE ON SCHEMA public TO "billings-migrator@my-project.iam";
  GRANT USAGE ON SCHEMA public TO "billings-app@my-project.iam";
  ALTER DEFAULT PRIVILEGES FOR ROLE "billings-migrator@my-project.iam" IN SCHEMA public
    GRANT SELECT, INSERT, UPDATE, DELETE ON TABLES TO "billings-app@my-project.iam";
  ALTER DEFAULT PRIVILEGES FOR ROLE "billings-migrator@my-project.iam" IN SCHEMA public
    GRANT USAGE, SELECT ON SEQUENCES TO "billings-app@my-project.iam";
  ```

**What has and has not been tested.** `terraform validate` passes for every stack against the real provider schemas, and the chart values render, pass schema validation and install into kind with a stand-in for the proxy. The Terraform has **never been applied to a real GCP project**, and the Auth Proxy with `--auto-iam-authn` has never run: expect to adjust both on first use. The IAM condition expression in particular is written from the documentation and has not been checked against a live Cloud SQL instance: if the proxy cannot connect after the first apply, look there first. The `prod` stack is a copy of `stg` with placeholder values.

## Other places to host the database

- **Local development and CI:** Docker. `make run` starts the compose Postgres and migrates it. The credentials are a throwaway `testuser:testpassword` that exist only in that container. It has one superuser, so it does not exercise the two-role split.
- **AWS RDS / Aurora:** not implemented. RDS has no Auth Proxy equivalent, so the app itself would have to mint the short-lived IAM token for each new connection (pgx's `BeforeConnect` hook with the AWS SDK's `rds/auth.BuildAuthToken`), and `migrate` needs the same. Until then RDS works with a password from Secrets Manager.
- **Self-hosted Postgres (a VM, CloudNativePG, Crunchy):** no IAM, so use certificates: `sslmode=verify-full&sslrootcert=...` for the server, and client certificate authentication (`sslcert`, `sslkey`) issued by cert-manager, so there is no password. Mount the files with `extraVolumes`.
- **A different database (Cassandra, MongoDB, DynamoDB):** only `internal/deps/postgres`, `internal/models`, `internal/db` and `cmd/migrate` are Postgres-specific. Add a factory ([dependencies.md](dependencies.md)), a schema tool for that database (point the chart's `migrations.command` at it), and credentials per the table above.

## Postgres for everything?

A reasonable default for many services, and it keeps the stateful footprint to one system. Postgres can stand in for a **job queue** (a table with `SELECT ... FOR UPDATE SKIP LOCKED`), **events** (the transactional outbox pattern, delivered by polling or `LISTEN/NOTIFY`), a **cache with expiry** (an `UNLOGGED` table with `expires_at` and a periodic delete) and **locks and scheduling** (`pg_advisory_lock`, which `migrate` uses). The costs: all of it shares connections and I/O with your data, `LISTEN/NOTIFY` does not work through a transaction-mode pooler, hot rows contend, and there is no native key expiry or consumer groups. Use it until a measurement says otherwise, and keep it behind a small interface (a `Queue` or `Cache` type) so moving one workload to Redis or a broker later means adding a dependency and swapping one implementation.
