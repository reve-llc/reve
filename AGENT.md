# Git and production releases

- Push your work to a feature branch and open a pull request into `master`. Wait for the API, web, and Android checks to pass before merging.
- Never push directly to `master` or `prod`. Merge changes into `master` through a pull request. Only the release workflow updates `prod`.
- The workflow tests the merged commit, deploys it to Cloud Run, and fast-forwards `prod` to that commit after the new revision receives all traffic. If a release fails, fix it through a pull request or rerun the failed release. See the [Cloud Run runbook](docs/gcp-pilot.md#automatic-deployments).
