# Provisioning contract

What a service built from this template needs from whoever provides its infrastructure, and how that looks for each way of hosting the database. The service does not create infrastructure. It is handed a connection and a schema to apply.

## Where the Terraform lives

| Layer | Owns | Lives in |
| --- | --- | --- |
| **Platform** | Cloud SQL instance, network, instance flags (`cloudsql.iam_authentication=on`), the GKE cluster, shared admin identities | The platform team's repo |
| **Service** | This service's database, its database users, in-database grants, service accounts, Workload Identity bindings | **This repo, `terraform/`** |
| **Deployment** | The Helm release, the migration Job | This repo, `charts/` |

The service layer lives with the service because it changes with it: a new service starts from the template and gets its database access in the same pull request, with no ticket to a central team and no shared repo that 60 apps must all edit. The platform layer stays separate because it is shared, slow-changing and high-risk.

`terraform/` is deliberately a thin, flat stack. Once two or three services have used it, move the common part into a versioned module in your platform modules repo and leave each service with a ten-line `module "database" { source = ... }` call. If you prefer a dedicated infrastructure repo per service, delete `terraform/` and keep the contract below: nothing in the Go code depends on where the Terraform lives.

State: one state per service per environment, in a remote backend (a GCS bucket). Run `terraform apply` from CI authenticated by Workload Identity Federation, not with a key file.

## The contract (independent of where Postgres runs)

For `DEPENDENCIES=postgres` the service needs all of the following to exist before first deploy:

1. **A database** for the service, on an instance that already exists.
2. **Two database identities:**
   - `<service>-migrator`: owns the schema, used only by the migration Job.
   - `<service>-app`: runtime, data access only.

   (One identity for both is fine to start with: leave `MIGRATE_DATABASE_URL` unset and the Job uses `DATABASE_URL`. Splitting later needs no code change.)
3. **Grants:** the migrator may `CREATE` in schema `public`; the app gets `CONNECT`, `USAGE` on the schema, and default privileges `SELECT, INSERT, UPDATE, DELETE` on tables (and `USAGE, SELECT` on sequences) created by the migrator.
4. **A network path** from the pods (and the migration Job) to the instance.
5. **Encrypted transport.** In `APP_ENV=production` the connection must be `sslmode=verify-full` or `verify-ca`, or a loopback or unix-socket connection to a sidecar that encrypts the hop (see [database.md](database.md)).
6. **Credentials delivered as env vars:** `DATABASE_URL`, and `MIGRATE_DATABASE_URL` for the Job. With IAM authentication these URLs contain no password.
7. **Pool budget:** pods x `DB_MAX_CONNS` plus the Job must fit under the instance's `max_connections`.

The service then runs the migrations (Job), waits for the connection before a pod becomes ready, and exports `dependency_up{dependency="postgres"}`.

## Credential policy: no long-lived secrets

The goal is that nothing needs rotating. Pick the first option that works for each kind of caller:

| Caller | Mechanism | Secret to manage |
| --- | --- | --- |
| Service pods on GKE | **Workload Identity** to a service account that is an **IAM database user**; the Auth Proxy (`--auto-iam-authn`) supplies a short-lived token | none |
| Migration Job | Same, with the migrator service account | none |
| Humans (debugging, support) | **Workforce Identity Federation** (your IdP) plus IAM database authentication through the proxy, preferably granted to a **group** so there is no per-person database user | none (the IdP session) |
| CI/CD (Terraform, deploys) | **Workload Identity Federation** from the CI system's OIDC token, impersonating a service account | none |
| A system with no IAM integration (self-hosted Postgres, Cassandra, some third parties) | Short-lived or automatically rotated credentials: mutual TLS with cert-manager, Vault dynamic secrets, or an operator-managed secret | owned by the rotation system |
| Last resort: a static password | Secret Manager, synced to a Kubernetes Secret, on a rotation schedule | the password |

Workforce identity is for people and workload identity is for software; the names are easy to confuse. Whether a given Cloud SQL version accepts a particular federated principal type (or a group) as a database user is worth confirming against the current Cloud SQL documentation before you rely on it.

Two honest leftovers. Cloud SQL always has a built-in `postgres` admin user: give it a random password in Secret Manager and treat it as break-glass only; nothing in this template uses it. And a rotated static password only reaches the app on restart (pgx reads the URL once), so a static-password setup needs a reloader or dynamic credentials. IAM authentication avoids the whole problem.

## Hosting options

### Local development and CI

Required: Docker. `make run DEPENDENCIES=postgres` starts the compose Postgres, applies the migrations, and runs the service against it.

- Credentials are a throwaway `testuser:testpassword` in `tools/docker/compose.yaml` and the Makefile. They exist only for that container on your machine.
- One database and one superuser: the dev setup does not exercise the two-role split.
- In CI the same image runs as a service container (see `.github/workflows/ci.yml`).
- `make test-integration` and `make conformance-postgres` run against it.

### Google Cloud SQL (the recommended path here)

Provisioned by `terraform/` against the platform's existing instance, IAM only:

```sh
cd terraform
cp terraform.tfvars.example terraform.tfvars   # edit
terraform init && terraform apply
```

It creates the database, two service accounts, their IAM database users, the grants, and the Workload Identity bindings, and prints `database_url`, `migrate_database_url` and the two service-account emails. It refuses to plan if the instance lacks `cloudsql.iam_authentication=on`. Feed the outputs to the chart (a complete example, linted in CI, is `charts/demo-go-app/ci/cloudsql-iam-values.yaml`):

```yaml
serviceAccount:
  annotations: {iam.gke.io/gcp-service-account: billings-app@my-project.iam.gserviceaccount.com}
config: {dependencies: [postgres]}
env:
  DATABASE_URL: postgres://billings-app%40my-project.iam@127.0.0.1:5432/billings?sslmode=disable   # no password
sidecars:
  - name: cloud-sql-proxy
    image: gcr.io/cloud-sql-connectors/cloud-sql-proxy:2.14.0
    args: ["--private-ip", "--auto-iam-authn", "--exit-zero-on-sigterm", "my-project:us-central1:shared-postgres"]
migrations:
  enabled: true
  serviceAccountName: billings-migrator          # an existing, Workload-Identity-annotated service account
  env: {MIGRATE_DATABASE_URL: "postgres://billings-migrator%40my-project.iam@127.0.0.1:5432/billings?sslmode=disable"}
  initContainers:                                # native sidecar so the Job can finish
    - name: cloud-sql-proxy
      image: gcr.io/cloud-sql-connectors/cloud-sql-proxy:2.14.0
      restartPolicy: Always
      args: ["--private-ip", "--auto-iam-authn", "--exit-zero-on-sigterm", "my-project:us-central1:shared-postgres"]
```

Things to know:

- The URLs are not secrets (no password), so they go in plain `env`.
- The Kubernetes ServiceAccounts must exist before the release: the migration Job runs as a pre-install hook, before the chart's own ServiceAccount is created.
- **Grants.** Terraform applies them with the `postgresql` provider, connecting through the Cloud SQL connector as the platform's db-admin IAM user (`db_admin_user`, `db_admin_service_account`). The machine running Terraform needs a network path to the instance. If you cannot arrange that, set `manage_grants = false` and run the SQL equivalent once as an admin:

  ```sql
  GRANT CONNECT ON DATABASE billings TO "billings-app@my-project.iam", "billings-migrator@my-project.iam";
  GRANT USAGE, CREATE ON SCHEMA public TO "billings-migrator@my-project.iam";
  GRANT USAGE ON SCHEMA public TO "billings-app@my-project.iam";
  ALTER DEFAULT PRIVILEGES FOR ROLE "billings-migrator@my-project.iam" IN SCHEMA public
    GRANT SELECT, INSERT, UPDATE, DELETE ON TABLES TO "billings-app@my-project.iam";
  ALTER DEFAULT PRIVILEGES FOR ROLE "billings-migrator@my-project.iam" IN SCHEMA public
    GRANT USAGE, SELECT ON SEQUENCES TO "billings-app@my-project.iam";
  ```
- `terraform validate` passes against the real provider schemas, but this stack has **not been applied** to a real project. Expect to adjust it on first use.

### AWS RDS / Aurora

Same contract, different pieces. Terraform: `aws_db_instance` with `iam_database_authentication_enabled = true`, an IAM policy allowing `rds-db:connect` on the database user, and an IAM role bound to the pod with IRSA or EKS Pod Identity. In the database: `CREATE USER "billings_app"; GRANT rds_iam TO "billings_app";` plus the same grants as above (the `postgresql` provider can do this).

What is **not implemented here:** RDS has no equivalent of the Auth Proxy, so the app itself must mint the 15-minute IAM token and use it as the password for each new connection. Add that to `internal/deps/postgres` behind a setting such as `DATABASE_AUTH=aws-iam`, using pgx's `BeforeConnect` hook and the AWS SDK's `rds/auth.BuildAuthToken`, and connect with `sslmode=verify-full` and the RDS CA bundle (`sslrootcert=...`, mounted with `extraVolumes`). The `migrate` command needs the same treatment, or its Job can obtain a token in an init container and pass it in `MIGRATE_DATABASE_URL`. Until you add that, RDS works with a password from Secrets Manager, with the rotation caveat above.

### Self-hosted Postgres (VM, or an operator such as CloudNativePG or Crunchy)

No IAM, so use certificates instead of passwords:

- The server's TLS certificate comes from your internal CA; the service connects with `sslmode=verify-full&sslrootcert=/etc/db/ca.pem` (mount the CA with `extraVolumes`).
- **Client certificate authentication:** `sslcert=` and `sslkey=` in the URL, with the certificate issued and renewed by cert-manager. The database user is the certificate's CN, so there is no password and renewal is automatic. Pods read the certificate at connect time from the mounted Secret; pair it with a reloader if you want renewed certificates picked up without waiting for pod restarts.
- Create the roles and grants with the `postgresql` provider, or declaratively through the operator's managed-roles feature.
- If you must use passwords, let the operator generate them into a Secret and restart pods when it changes.

Everything else (migrations, readiness, metrics, chart) is identical.

### A non-Postgres database (Cassandra, MongoDB, DynamoDB, ...)

Only `internal/deps/postgres`, `internal/models`, `internal/db` and `cmd/migrate` are Postgres-specific. For anything else you provide three things and the template supplies the rest (readiness, `dependency_up`, shutdown, chart wiring):

1. **A factory** in `internal/deps/<name>/`, registered in `cmd/web/dependencies.go`, and `DEPENDENCIES=cassandra`. For Cassandra with gocql (this compiles against the current driver):

   ```go
   func Factory(ctx context.Context, env deps.Env) (deps.Dependency, error) {
       hosts, ok := env.Lookup.String("CASSANDRA_HOSTS") // "10.0.0.1,10.0.0.2"
       if !ok {
           return nil, fmt.Errorf("CASSANDRA_HOSTS is required")
       }
       keyspace, ok := env.Lookup.String("CASSANDRA_KEYSPACE")
       if !ok {
           return nil, fmt.Errorf("CASSANDRA_KEYSPACE is required")
       }

       cluster := gocql.NewCluster(strings.Split(hosts, ",")...)
       cluster.Keyspace = keyspace
       cluster.Consistency = gocql.LocalQuorum
       cluster.ConnectTimeout = 2 * time.Second

       // gocql dials when the session is created, so unlike the postgres pool
       // this fails startup if no node is reachable. Readiness covers it afterwards.
       session, err := cluster.CreateSession()
       if err != nil {
           return nil, fmt.Errorf("connect to cassandra: %w", err)
       }
       return deps.NewFunc("cassandra",
           func(ctx context.Context) error {
               return session.Query("SELECT now() FROM system.local").WithContext(ctx).Exec()
           },
           session.Close,
       ), nil
   }
   ```
2. **A schema tool.** `cmd/migrate` is goose for Postgres only. For Cassandra use a CQL migration tool (or your own Job applying CQL files), wired through the chart's `migrations.command`, which defaults to `["/app/migrate", "up"]`. Keep the shape: run once per release, with a separate credential.
3. **Credentials.** Cassandra has no IAM database authentication. Use mutual TLS with cert-manager-issued certificates (`cluster.SslOpts`) or Vault dynamic credentials, per the table above.

Delete `internal/db`, `internal/models` and `cmd/migrate` if the service has no Postgres at all.

## Postgres for everything?

A reasonable default for most services, and it keeps the operational footprint to one stateful dependency. Postgres can stand in for:

- **a job queue:** a table with `SELECT ... FOR UPDATE SKIP LOCKED` (workers claim rows without blocking each other);
- **events and fan-out:** the transactional outbox pattern (write the event in the same transaction as the data), delivered by polling or `LISTEN/NOTIFY`;
- **a cache with expiry:** an `UNLOGGED` table with an `expires_at` column and a periodic delete (slower than Redis, which is the trade);
- **scheduled work and locks:** `pg_advisory_lock`, the same mechanism `migrate` uses.

The costs to weigh: all of this shares connections and I/O with your data, so heavy queue or cache traffic competes with your transactions and your connection budget; `LISTEN/NOTIFY` does not work through a pooler in transaction mode; hot rows contend; there is no native key expiry and no streaming consumer groups. Use it until a measured bottleneck says otherwise, and keep the access behind a small interface in your code (a `Queue` or `Cache` type), so moving one workload to Redis or a broker later means adding a dependency (see [dependencies.md](dependencies.md)) and swapping one implementation.
