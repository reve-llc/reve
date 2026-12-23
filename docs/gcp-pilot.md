# Google Cloud pilot setup

Use the dedicated pilot project and its own billing account. Keep Cloud Run restricted to operators during setup. For workspace access, expose the HTTPS service and let Reve authenticate accounts and enforce property permissions.

## Provision the pilot resources

1. Enable Cloud Run, Artifact Registry, Cloud SQL, and Secret Manager in the pilot project. Create a Docker repository in Artifact Registry. Use the same region for Cloud Run, the registry, the database, and storage.
2. Create a Cloud SQL for PostgreSQL 18 instance with backups and deletion protection. Use the [Cloud SQL Auth Proxy](https://docs.cloud.google.com/sql/docs/postgres/sql-proxy) to administer it. Create an empty `reve` database and two login roles. Let `reve_migrator` own the schema and its tables. Give `reve_app` schema usage, table read and write access, and sequence usage. Set those grants as default privileges for objects created by `reve_migrator`, and keep `schema_migrations` writable only by that role.
3. Create distinct Cloud Run service accounts for migrations and serving. Give each `roles/cloudsql.client` and access only to the database secret it uses. Store the two PostgreSQL URLs as `reve-migrator-database-url` and `reve-app-database-url`. Use the associated database role for each URL. For the [Cloud Run Unix socket](https://docs.cloud.google.com/sql/docs/postgres/connect-run), use this form with a URL-encoded password and the actual instance connection name.

   ```text
   postgresql://ROLE:PASSWORD@/reve?host=/cloudsql/PROJECT:REGION:INSTANCE&sslmode=disable
   ```

   The Cloud SQL connector encrypts the connection to the instance.

4. Create a Cloud Storage bucket with public access prevention and uniform bucket-level access. Give the serving service account `roles/storage.objectViewer` on the bucket and `roles/storage.objectUser` with a condition that restricts it to object resource names under `evidence/`. Replacing an object requires both create and delete permissions. Cloud Run supplies the credentials for the serving service account automatically.

## Automatic deployments

Open a pull request into `master`. After the API, web, and Android checks pass, merge it through GitHub. The merge runs those checks on the resulting `master` commit before releasing it. Follow the [repository release rules](../AGENT.md).

GitHub Actions uses Workload Identity Federation to impersonate `reve-deployer`. Restrict the provider to `push` runs of `reve-llc/reve/.github/workflows/verify.yml` on `refs/heads/master`, with the repository and owner IDs pinned. Before deployment, the job verifies that a pull request merged the exact commit into `master` and that the commit is still the branch tip. The deployment identity can publish images to the pilot repository, update the existing service and migration job, and use their service accounts.

The GitHub ruleset for `master` requires a PR and passing checks. The `prod` ruleset allows only deploy keys to update the branch. Keep one write-enabled deploy key for the release workflow. Store its private key in Secret Manager as `reve-prod-github-deploy-key` and grant `reve-deployer` access to that secret. Other deploy keys should be read-only.

The workflow publishes an image, runs the migration job with its digest, and updates the web service after migration succeeds. Once the expected revision receives all traffic, GitHub Actions fast-forwards `prod` to the deployed commit. The serving version and `prod` remain in place if migrations fail. Make migrations compatible with the current revision because it continues to serve while migrations run.

To recover from a transient failure, rerun the failed workflow while the merge commit is still at the tip of `master`. If a newer pull request has merged, follow the release run for that commit.

## First deployment and manual recovery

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
  --set-env-vars="REVE_MEDIA_BACKEND=gcs,REVE_MEDIA_BUCKET=$bucket" \
  --set-secrets=DATABASE_URL=reve-app-database-url:1
```

With an operator account that has `roles/run.invoker`, run `gcloud run services proxy` for `reve-pilot` under the same account, project, and region. Use the proxy to check that `/api/v1/health` returns `204`, `/sign-in` loads, and `/api/v1/properties` returns `401` without a Reve session. Before admitting testers, verify an authorized upload, an exact retry, and a range download with the actual storage backend. Then complete the [hosted Web pilot checks](limited-pilot.md#hosted-web-pilot).

After the authentication checks pass, allow browsers to reach Reve's sign-in page.

```sh
gcloud --account="$account" --project="$project" run services update reve-pilot \
  --region="$region" --no-invoker-iam-check
```

Open `/` in a fresh browser without Google Cloud credentials. Check that demo listings load, **Sign in** opens on the same origin, and the invited account opens the workspace for its role. Confirm that a browser without a Reve session cannot load the workspace properties API.

## Google sign-in

Reve can use Google on the web after an invited user accepts their Reve invitation. Google uses the account's verified email for the first link and a stable Google account ID on subsequent sign-ins. For addresses whose mailboxes Google does not manage, the user confirms the link once with their Reve password. Their existing role and property assignments still apply.

1. In [Google Auth Platform](https://console.cloud.google.com/auth/overview), configure the pilot's branding and audience. Use the approved pilot test users while the OAuth app is in testing. Create a **Web application** OAuth client. For the current hosted pilot, register this exact authorized redirect URI:

   ```text
   https://reve-pilot-2eyqh2nvsa-ue.a.run.app/api/v1/session/google/callback
   ```

   For a different deployment, use its canonical HTTPS workspace origin with the same callback path. The server requests only `openid` and `email`. It does not need an authorized JavaScript origin.
2. Store the OAuth client ID and secret in Secret Manager as `reve-google-oauth-client-id` and `reve-google-oauth-client-secret`. Grant the serving service account `roles/secretmanager.secretAccessor` on these two secrets. Keep access limited to the serving account and authorized operators.
3. After the Google sign-in version is live, update the Cloud Run service. Set `origin` to the workspace origin without a trailing slash and substitute the active numeric secret versions for `1`. Keep the existing database and media configuration in place.

   ```sh
   gcloud --account="$account" --project="$project" run services update reve-pilot \
     --region="$region" --update-env-vars="REVE_GOOGLE_ORIGIN=$origin" \
     --update-secrets="REVE_GOOGLE_CLIENT_ID=reve-google-oauth-client-id:1,REVE_GOOGLE_CLIENT_SECRET=reve-google-oauth-client-secret:1"
   ```

4. In a fresh browser, open a protected workspace link and sign in with an accepted pilot account's matching Google email. Confirm the requested record opens and the account has its original role and property access. Sign out and repeat to verify the link. Cancel an authorization, then try a Google test account that has no Reve invitation. Confirm both attempts return to sign-in without a workspace session. Sign in with email and password to verify the existing option.

To turn the feature off, remove `REVE_GOOGLE_ORIGIN`, `REVE_GOOGLE_CLIENT_ID`, and `REVE_GOOGLE_CLIENT_SECRET` from the Cloud Run service in the same update. Email and password remain available with or without Google. The automatic image-only release preserves the existing service configuration.

## Automatic job dispatch

Cloud Scheduler sends a POST to the serving revision every minute, including when Cloud Run has scaled to zero. The release workflow sets the audience to the full endpoint URL and the subject to the unique numeric ID of the dedicated `reve-scheduler` service account. That identity needs no project roles or database access. The API verifies the Google ID token before running the same transactional sweep as `reve schedule`. The trigger is absent when both settings are unset.

For a new pilot, enable `cloudscheduler.googleapis.com`, create the service account and check its `uniqueId` against `REVE_SCHEDULER_SUBJECT` in the release workflow before deployment. After the release succeeds, create the trigger once.

```sh
project=reve-rentals-pilot
region=us-east1
target=https://reve-pilot-2eyqh2nvsa-ue.a.run.app/internal/schedule
gcloud scheduler jobs create http reve-schedule --project="$project" --location="$region" \
  --schedule='* * * * *' --time-zone=Etc/UTC --attempt-deadline=55s \
  --uri="$target" --http-method=POST --oidc-token-audience="$target" \
  --oidc-service-account-email="reve-scheduler@$project.iam.gserviceaccount.com"
gcloud scheduler jobs describe reve-schedule --project="$project" --location="$region" \
  --format='yaml(state,lastAttemptTime,status,scheduleTime)'
```

Check for HTTP 204 in Cloud Run request logs on consecutive minutes. A failure returns a non-success status to Scheduler. The next sweep catches up from each property's committed cursor. To suspend the external trigger, pause `reve-schedule` in Cloud Scheduler. Startup and in-process sweeps still run.
