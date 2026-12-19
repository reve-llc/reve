# Limited pilot

[Issue #10](https://github.com/reve-llc/reve/issues/10) tracks the synthetic workflow, Android internal testing, and Web access for one managed property. Record the tested commit and results there. Verify the hosted Web workspace and the Play installation separately.

## Synthetic verification

Use the local synthetic setup in [README](../README.md). Run the PostgreSQL integration test against a database available to your local test role.

```sh
createdb reve_pilot_test
REVE_TEST_DATABASE_URL='postgresql:///reve_pilot_test' go test -race ./server -run '^TestLimitedPilot$' -count=1
```

The test creates its own schema and fixtures. It exercises the same API with native bearer authentication and a browser session cookie. It verifies a linked Casa Maré checkout, cleaning, and staffed check-in, with a separate Villa Jacaranda assignment. It checks an interrupted photo upload and an exact retry, shortage and follow-up claims, category limits above and below a general limit, the manual decision at exact equality, and the owner’s service and income alerts. It also verifies chat references, job and media scope, and exact replay without duplicate records.

On the same commit, exercise the client workflow with the synthetic properties and assigned workers. Capture the required photo offline, close and reopen the Android app, and confirm that the queued photo and work sync after reconnecting. Check that a partial upload exposes no photo, and a retry attaches one. Use Web to follow the owner alert and open the completed service. Open the linked records from chat in both clients, verify the shared history and read state, then try the links as the other property’s owner and worker. Record the client results independently of the API test. The API test uses an in-memory object store. Verify the Android queue, browser rendering, and live Firebase delivery with the clients and the matching environment.

You can compile a release bundle against a reserved test origin to check packaging. Use the approved HTTPS workspace origin and the registered upload key for the internal release.

```sh
cd android
./gradlew :app:bundleRelease -PreveApiUrl=https://reve-pilot-fixture.invalid
```

## Hosted Web pilot

Use the approved HTTPS host, PostgreSQL database, private media bucket, and real property record. Follow the hosted settings in [README](../README.md#permissions-and-storage). Run migrations with the migration role. Keep synthetic seeding disabled in the hosted database.

For the Google Cloud deployment, follow the [Cloud Run setup](gcp-pilot.md).

Build the Web bundle and Go service from the tested commit. Start the service behind HTTPS with the production database and private media store. In a fresh database, provision the approved property and its verified access instructions through the authorized operator process. Use that property’s UUID with `reve invite-manager EMAIL PROPERTY_ID`. The manager can invite the approved owner and worker from the workspace. Share invitations privately.

Verify the Web sign-in and assigned property with a pilot account. Check an authorized evidence download and confirm that a signed-out session cannot open the same record. Record the deployed commit, host, and the access and media results without including credentials or invitation codes.

## Android internal testing

1. Use the authorized Play Console account and create or locate the listing for `com.revellc.reve`. The first listing requires account access and the Play Console declarations. [Create and set up an app](https://support.google.com/googleplay/android-developer/answer/9859152).
2. Build from the tested commit for the real HTTPS origin. Sign the AAB with the registered upload key and use a version code higher than any previously uploaded build. [Sign your app](https://developer.android.com/studio/publish/app-signing).
3. Release the signed bundle on the Internal testing track for the approved tester group. Install from the Play opt-in link and verify sign-in and the assigned property. Record the active version code and the installation result. [Set up an internal test](https://support.google.com/googleplay/android-developer/answer/9845334).
4. If Firebase is configured for this rollout, use a tester device with Google Play services to verify push delivery and authorized record navigation. The in-app inbox can be verified separately using the same saved alert.
