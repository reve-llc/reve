# Reve property operations

Reve connects property service, spending approvals and booking operations. Start with [UI designs by role](docs/roles/README.md) for the master design, requirements and flows for Admin, Worker, Owner, Inspector and Guest. The [Android design guide](docs/android-design.md) covers the shared Service Handover design and the Impeccable review checklist. The [prototype](prototype/index.html) compares it with the Orchard concept. The existing Reve demo remains the workflow reference for the first release.

## First release

- One Android app built with Kotlin and Jetpack Compose. Workers can access downloaded jobs, record arrival and departure, record progress, and capture evidence offline. A device-local cache and upload queue sync the work when the device reconnects.
- One React and TypeScript web app with matching owner, worker, and manager workspaces.
- One Go API for both clients. PostgreSQL holds operational records, and private object storage holds photos and videos. The API enforces record and media permissions for both clients.

The [Reve operations pilot](https://github.com/reve-llc/reve/issues/11) tracks the build order and release checks. After workflow verification, the limited pilot uses Android internal testing and a hosted web workspace with two demo properties, Casa Maré and Villa Jacaranda. Real property onboarding follows in a later phase. See the [limited pilot runbook](docs/limited-pilot.md) for verification and rollout.

## Public property portfolio

The public site opens the [Rêve Tropical sales portfolio](web/src/rentals/portfolio.json) at `/properties`. This is a one-time import from the [sales directory](https://reve-tropical.alterestate.com/propiedades?listing_type=1&currency=USD&page=1). Edit listings in the JSON file and [agency contacts](web/src/rentals/agency.tsx) locally. The catalog has no connection to workspace records or Direct bookings.

On `/contacto`, the inquiry form opens an email draft by default. For direct sending, set `REVE_CONTACT_SMTP_HOST` (hostname only), `REVE_CONTACT_SMTP_USER` and `REVE_CONTACT_SMTP_PASSWORD` on the server. Supply credentials through the deployment secret store. The mail account must support implicit TLS on port 465, PLAIN authentication and sending as `admin@reve-tropical.com`. Inquiries go only to this office address with the visitor’s email in Reply-To. The form keeps its draft if delivery cannot be confirmed. The [Plaza Colonial map](web/src/rentals/plaza-colonial.svg) uses [OpenStreetMap data](https://www.openstreetmap.org/copyright).

Keep property codes stable. Put additional codes for the same listing in `aliases`. Store photos in `web/src/rentals/portfolio/` as `CODE-01.webp` through the listed `photoCount`, cover first. The Dusk gallery uses one-based photo numbers in [sales.tsx](web/src/rentals/sales.tsx). Update [covers and featured slides](web/src/rentals/portfolio.ts) for card images and opening photos. The production build uses the same selections to preload the first photo. Edit `priority` in sales.tsx to change the collection order. A null USD price asks visitors to contact the agent. The Go service redirects old `/propiedad/…-CODE` paths on this host. Traffic to the original domain needs forwarding from its operator.

For projects with several floor plans, keep the lowest-priced plan on the listing and put the others in `additionalPlans` in ascending USD price order. Supply bedrooms, USD price, interior area and lot size for each plan. The sale filters use the first qualifying plan for the card, sort and detail. See COCO TOPIA (#1009) in the [portfolio](web/src/rentals/portfolio.json).

### Optional property models

To enable **3D view** on a sale listing, add a self-contained binary glTF 2.0 model at `web/src/rentals/portfolio/CODE.glb` and rebuild the web app. Use the primary property code. Alternate codes open the same model. Export a static scene with embedded textures and standard mesh data, without external files or compression extensions. Treat the file as public. Removing it and rebuilding hides the action. No model file is required for a photo gallery.

The Chrome check in [check-property-3d.cjs](scripts/check-property-3d.cjs) builds a temporary catalog and model. From `web/`, after installing both web and `scripts/owner-browser` packages, run `NODE_PATH="$PWD/node_modules:$PWD/../scripts/owner-browser/node_modules" node ../scripts/check-property-3d.cjs`.

## Run the workspace locally

Use Go 1.26 or later, PostgreSQL 18, Node.js 22 or later and npm. Android also requires JDK 17 and Android SDK 36.

1. Create an empty PostgreSQL database for local development. Set `DATABASE_URL` to its connection URL. For example, with a local PostgreSQL role that can create a database:

   ```sh
   createdb reve_dev
   export DATABASE_URL='postgres:///reve_dev?host=/var/run/postgresql'
   go run ./server migrate
   ```

2. Choose a local test password of 12–72 bytes and set `REVE_FIXTURE_PASSWORD` in your shell. Seed the synthetic properties.

   ```sh
   REVE_ALLOW_SYNTHETIC_SEED=1 go run ./server seed
   ```

   | Property | Owner | Assigned worker |
   | --- | --- | --- |
   | Casa Maré | Inês Duarte (`ines@example.test`) | Mateo Cruz (`mateo@example.test`) |
   | Villa Jacaranda | Elena Reyes (`elena@example.test`) | Lucía Vega (`lucia@example.test`) |

   Sign in as `manager@example.test` to view and invite users to both properties. All five synthetic accounts use the local test password. Repeating the seed preserves existing records and passwords.

3. Build the web app and start the Go service. Open [Rêve Tropical](http://127.0.0.1:8080) to browse properties for sale, open [Stays](http://127.0.0.1:8080/stays) directly for the demo rentals or select **Sign in** to open one workspace for all your assigned roles. Use **All** for every section and **Settings** to arrange up to three account favorites. Reve checks access per property and assignment. See [combined access and operator exceptions](docs/api.md#combined-workspace).

   ```sh
   npm --prefix web ci
   npm --prefix web run build
   REVE_LOCAL_HTTP=1 go run ./server serve
   ```

   For frontend development, run `npm --prefix web run dev` alongside the service. Vite proxies the API to Go.

4. Build and install the Android debug app on an emulator. Its API address is `http://10.0.2.2:8080`. If the service uses another loopback port, pass `-PreveDebugPort=<port>` when building.

   ```sh
   cd android
   ./gradlew :app:assembleDebug
   adb install -r app/build/outputs/apk/debug/app-debug.apk
   ```

## Permissions and storage

The [workspace API contract](docs/api.md) defines role access, sessions, invitations, and the shared record shapes. Managers create owner and worker invitations in **Invitations**. An operator can bootstrap or extend manager access with `go run ./server invite-manager EMAIL PROPERTY_ID`. Share the returned code privately. The recipient enters it under **Accept invitation**, then signs in with the invited email.

To invite someone without an email or password, open **Invitations** as Manager (under **All** on Android). Choose **QR code or link**, enter the person’s name, select their role and property, then choose **Create account**. Share the QR image or link privately. The recipient can scan it inside Reve under **Accept an invitation**, paste the link there, or open the link and confirm browser sign-in. Each invitation works once within 48 hours. Use **New invitation** on the same account to move access to a new device or **Revoke** to end access.

For a hosted environment, run migrations with a migration role and run the API with a separate role limited to the application's tables. Keep `REVE_LOCAL_HTTP` unset, put the Go service behind an HTTPS reverse proxy and preserve the incoming Host header. Reve shares sign-in and invitation attempt limits across instances through PostgreSQL. Build a hosted Android app with `-PreveApiUrl=https://<your-workspace-host>`.

Managers can configure required supplies and their storage locations under each property's checklist instructions. The assigned job keeps a copy of that pick list. Workers can confirm pickup, send supply and extra-service claims, and submit queued claims after Android reconnects. Managers can resolve claims or schedule linked follow-up jobs from job details.

Choose **Workflow** to assign an ordered checklist or **Task** for instructions with optional live evidence. To schedule either automatically, open **All → Job profiles** on Android or **Jobs → Job profiles** on the web. Add a guest or recurring rule to Default. Open **Properties → a property → Automatic jobs and stays** to enter stays, set workers or select another profile. See [job profiles and timing](docs/api.md#automatic-jobs) for the scheduler and deployment behavior.

For a [guided walkthrough](docs/android-design.md#guided-walkthrough), schedule the same checklist version at the same property. Each step requires exactly one live photo or one live video. Accepting it advances to the next step or finishes the visit. A manager opens the completed job’s checklist, checks the media for private details, selects **Set as reference**, confirms where to stand at every stop and saves. Later workers see one stop at a time with its example. To change the guide, open another completed visit and choose **Replace reference**. Completing a visit never changes the guide automatically.

Android and web use the live camera for evidence, repair photos and receipts. Allow camera access and use HTTPS or localhost in the browser. Video recording is silent and stops after 20 seconds or at the size limit. Workers can retake a capture before using it. There is no gallery or file picker.

The Go API can store checklist evidence and stream private media from S3-compatible object storage. Set `REVE_MEDIA_BUCKET` and `AWS_REGION`, and supply credentials through the standard AWS SDK credential chain. Use `REVE_S3_ENDPOINT` for an S3-compatible provider such as MinIO. Block public access at the bucket and grant the API read access to workspace media and both `s3:PutObject` and `s3:DeleteObject` for the `evidence/` prefix. The API removes pending uploads superseded by another capture or a claim reassignment. Configure any reverse proxy to allow evidence request bodies up to 32 MiB. Use HTTPS for remote storage. The local loopback development mode also supports an HTTP endpoint and can run before a bucket is configured. Media links are authenticated API URLs scoped to property membership and job assignment.

For Google Cloud Storage, set `REVE_MEDIA_BACKEND=gcs` and `REVE_MEDIA_BUCKET`. The API uses Google Application Default Credentials. Grant its service identity read access to the private bucket and permission to create, replace and delete objects under `evidence/`. See the [Cloud Run setup](docs/gcp-pilot.md) for the pilot configuration.

## Android push

The notification inbox and property preferences work without Firebase. To enable Android push, register the Android application ID `com.revellc.reve` in a Firebase project, enable the Firebase Cloud Messaging API, and place the downloaded `google-services.json` in `android/app/` before building. The file is ignored by Git. A build without this file displays the in-app inbox and indicates that Android push is unavailable.

Set `REVE_FCM_PROJECT_ID` on the Go service and provide Google Application Default Credentials with permission to send FCM messages to that project. Use the same Firebase project for the Android client and server. Keep server credentials out of the app and repository. Without a project ID the Go service runs without push delivery. [Firebase Android setup](https://firebase.google.com/docs/android/setup) and [FCM server authorization](https://firebase.google.com/docs/cloud-messaging/send/v1-api) describe the project configuration.

On an Android device with Google Play services, owners can enable push under **Notifications**. Workers and managers can enable it under **Chat**. Android asks for permission when required. System notifications show a generic message and open the authorized record or chat. The inbox retains the original record if a provider delivery fails. The server retries transient delivery failures for up to one day while the registration is active. The integration tests use a controlled sender without cloud credentials. Verify delivery on a configured device to check the live Firebase connection.

## Verify

Run `go test ./...` and `npm --prefix web run build`. Set `REVE_TEST_DATABASE_URL` to a test PostgreSQL database to exercise authorization, invitations, migrations, ordered checklist completion, evidence retry and media access. The test creates and drops its own schema. Build the Android debug app and check inspection queue recovery with `cd android && ./gradlew :app:assembleDebug :app:testDebugUnitTest`.

To check direct fixture links on an emulator, sign in as the synthetic worker and issue an explicit intent with the fixture's job or photo ID. The debug app opens the regular authenticated job view or evidence preview.

```sh
adb shell am start -a android.intent.action.VIEW -d "reve-fixture://jobs/$FIXTURE_JOB_ID" -n com.revellc.reve/.MainActivity
adb shell am start -a android.intent.action.VIEW -d "reve-fixture://media/$FIXTURE_PHOTO_ID" -n com.revellc.reve/.MainActivity
```

## Accounting and inspection pilot

See [property workflows and permissions](docs/property-workflows.md), [accounting and migration](docs/accounting.md) and [the four phone roles](docs/android-design.md). The payment and accounting adapters are simulators. The Admin label retains the existing manager identity.
