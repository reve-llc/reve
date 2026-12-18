# Reve property operations

Reve helps owners, workers, and managers coordinate property service, spending approvals, and received income. The existing Reve demo is the design and workflow reference for the first release.

## First release

- One Android app built with Kotlin and Jetpack Compose. Workers can access downloaded jobs, record progress, and capture evidence offline. A device-local cache and upload queue sync the work when the device reconnects.
- One React and TypeScript web app with matching owner, worker, and manager workspaces.
- One Go API for both clients. PostgreSQL holds operational records, and private object storage holds photos and videos. The API enforces record and media permissions for both clients.

The [Reve operations pilot](https://github.com/reve-llc/reve/issues/11) tracks the build order and release checks. The pilot targets Android internal testing and web access at one managed property after the workflow passes verification with two synthetic properties.
