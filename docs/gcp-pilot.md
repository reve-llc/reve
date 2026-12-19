# Google Cloud pilot setup

Use the dedicated pilot project and its own billing account. Keep Cloud Run restricted to operators during setup. The public HTTPS entry point for Web and Android must apply the sign-in rate limits described in [README](../README.md#permissions-and-storage).

## Provision the pilot resources

1. Enable Cloud Run, Artifact Registry, Cloud SQL, and Secret Manager in the pilot project. Create a Docker repository in Artifact Registry. Use the same region for Cloud Run, the registry, the database, and storage.
2. Create a Cloud SQL for PostgreSQL 18 instance with backups and deletion protection. Use the [Cloud SQL Auth Proxy](https://docs.cloud.google.com/sql/docs/postgres/sql-proxy) to administer it. Create an empty `reve` database and two login roles. Let `reve_migrator` own the schema and its tables. Give `reve_app` schema usage, table read and write access, and sequence usage. Set those grants as default privileges for objects created by `reve_migrator`, and keep `schema_migrations` writable only by that role.
3. Create a Cloud Storage bucket with public access prevention and uniform bucket-level access. Give a dedicated storage service account permission to read media and to create and replace objects under `evidence/`. Replacing an object in Cloud Storage requires create and delete permissions. Create an [HMAC key for the storage account](https://docs.cloud.google.com/storage/docs/authentication/hmackeys) and store its ID and secret in Secret Manager.
4. Create distinct Cloud Run service accounts for migrations and serving. Give each `roles/cloudsql.client` and access only to the secrets it uses. Store the two PostgreSQL URLs as `reve-migrator-database-url` and `reve-app-database-url`. Use the associated database role for each URL. For the [Cloud Run Unix socket](https://docs.cloud.google.com/sql/docs/postgres/connect-run), use this form with a URL-encoded password and the actual instance connection name.

   ```text
   postgresql://ROLE:PASSWORD@/reve?host=/cloudsql/PROJECT:REGION:INSTANCE&sslmode=disable
   ```

   The Cloud SQL connector encrypts the connection to the instance. Store the storage credentials as `reve-media-access-key-id` and `reve-media-secret-access-key`. Give the serving account access to both.

## Migrate and deploy

Build the Docker image from the tested commit as `linux/amd64` and push it to the pilot's Artifact Registry. Use the pushed digest for both the job and the service. Set the following values in the deployment shell.

| Variable | Value |
| --- | --- |
| `account`, `project`, `region` | Dedicated Google Cloud account, project ID, and deployment region |
| `image` | Artifact Registry image reference with its digest |
| `connection` | Cloud SQL instance connection name |
| `migrator_account`, `app_account` | Cloud Run service account emails |
| `bucket` | Private Cloud Storage bucket name |

Run the migrations before sending traffic to the service. The commands assume new secrets with version `1`. Substitute the active version of each secret on subsequent deployments.

```sh
gcloud --account="$account" --project="$project" run jobs deploy reve-migrate \
  --region="$region" --image="$image" --service-account="$migrator_account" \
  --set-cloudsql-instances="$connection" --args=migrate --max-retries=0 \
  --set-secrets=DATABASE_URL=reve-migrator-database-url:1 --wait

gcloud --account="$account" --project="$project" run deploy reve-pilot \
  --region="$region" --image="$image" --service-account="$app_account" \
  --set-cloudsql-instances="$connection" --port=8080 --timeout=300s \
  --concurrency=8 --memory=512Mi \
  --startup-probe=httpGet.path=/api/v1/health,httpGet.port=8080,periodSeconds=5,timeoutSeconds=3,failureThreshold=12 \
  --invoker-iam-check --no-allow-unauthenticated --min=0 --max=2 \
  --set-env-vars="REVE_MEDIA_BUCKET=$bucket,REVE_S3_ENDPOINT=https://storage.googleapis.com,AWS_REGION=auto,AWS_REQUEST_CHECKSUM_CALCULATION=when_required,AWS_RESPONSE_CHECKSUM_VALIDATION=when_required" \
  --set-secrets=DATABASE_URL=reve-app-database-url:1,AWS_ACCESS_KEY_ID=reve-media-access-key-id:1,AWS_SECRET_ACCESS_KEY=reve-media-secret-access-key:1
```

With an operator account that has `roles/run.invoker`, run `gcloud run services proxy` for `reve-pilot` under the same account, project, and region. Use the proxy to check that `/api/v1/health` returns `204`, `/sign-in` loads, and `/api/v1/properties` returns `401` without a Reve session. Before admitting testers, verify an authorized upload, an exact retry, and a range download with the actual storage backend. Then complete the [hosted Web pilot checks](limited-pilot.md#hosted-web-pilot).
