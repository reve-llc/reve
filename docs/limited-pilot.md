# Limited pilot

[Issue #10](https://github.com/reve-llc/reve/issues/10) tracks the synthetic workflow, Android internal testing, and hosted web access for Casa Maré and Villa Jacaranda. Record the tested commit and results there. Verify the hosted web workspace and the Play installation separately.

For reservations, guest workflows, channel access and payout recovery, run the [multi-channel booking rehearsal](booking-pilot.md).

## Synthetic verification

Use the local synthetic setup in [README](../README.md). Run the PostgreSQL integration test against a database available to your local test role.

```sh
createdb reve_pilot_test
REVE_TEST_DATABASE_URL='postgresql:///reve_pilot_test' go test -race ./server -run '^TestLimitedPilot$' -count=1
```

The test creates its own schema and fixtures. It exercises the same API with native bearer authentication and a browser session cookie. It verifies a linked Casa Maré checkout, cleaning, and staffed check-in, with a separate Villa Jacaranda assignment. It checks an interrupted photo upload and an exact retry, shortage and follow-up claims, category limits above and below a general limit, the manual decision at exact equality, and the owner’s service and income alerts. It also verifies chat references, job and media scope, and exact replay without duplicate records.

For the [guided walkthrough](android-design.md#guided-walkthrough), use a photo stop and a video stop. Have a manager choose the completed visit, then assign the same route to a second worker. Check the directions, reference playback, camera denial, retake and repeat completion. Verify the reference stays fixed until the manager replaces it and the second worker cannot access the original job.

On the same commit, exercise the client workflow with the synthetic properties and assigned workers. Capture the required photo offline, close and reopen the Android app, and confirm that the queued photo and work sync after reconnecting. Check that a partial upload exposes no photo, and a retry attaches one. Use Web to follow the owner alert and open the completed service. Open the linked records from chat in both clients, verify the shared history and read state, then try the links as the other property’s owner and worker. Record the client results independently of the API test. The API test uses an in-memory object store. Verify the Android queue, browser rendering, and live Firebase delivery with the clients and the matching environment.

You can compile a release bundle against a reserved test origin to check packaging. Use the approved HTTPS workspace origin and the registered upload key for the internal release.

```sh
cd android
./gradlew :app:bundleRelease -PreveApiUrl=https://reve-pilot-fixture.invalid
```

## Hosted web pilot

Use the approved HTTPS host, PostgreSQL database, and private media bucket. Follow the hosted settings in [README](../README.md#permissions-and-storage). Run migrations with the migration role and keep the normal synthetic seed command disabled in the hosted environment.

For deployment, follow the [Cloud Run setup](gcp-pilot.md). Use the two approved demo property records, Casa Maré and Villa Jacaranda. Defer real property onboarding to a later phase.

Verify web sign-in with demo manager, owner, and worker accounts. Check that the manager can open both demo properties and that each owner and worker sees the records permitted by their role and assignment. Check an authorized evidence download and verify that signed-out and other-property accounts cannot open the same record. Record the deployed commit, host, and the access and media results without including credentials or invitation codes.

## Android internal testing

1. Use the authorized Play Console account and create or locate the listing for `com.revellc.reve`. For the first listing, the account owner must complete the required Play Console declarations and accept the Play App Signing terms. [Create and set up an app](https://support.google.com/googleplay/android-developer/answer/9859152).
2. For the 0.2.0 pilot (version code 2), build the release AAB from the tested commit using `-PreveApiUrl` with the approved HTTPS workspace origin. Sign it with the upload key for the listing and use a version code higher than any previously uploaded build. Verify the signed bundle and record its commit and version code. [Sign your app](https://developer.android.com/studio/publish/app-signing).
3. Release the signed bundle on the Internal testing track for the approved tester group. On a test device or profile without a sideloaded Reve build, opt in with an approved tester account and install through Google Play. Check that the installed version matches the active internal release, then verify sign-in and the assigned demo property. Record the installer, version code, and result. Record direct APK smoke tests separately from the Play installation. [Set up an internal test](https://support.google.com/googleplay/android-developer/answer/9845334).
4. If Firebase is configured for this rollout, use a tester device with Google Play services to verify push delivery and authorized record navigation. The in-app inbox can be verified separately using the same saved alert.
