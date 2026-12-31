# Android design guide

Start with the [role index](roles/README.md). The five [Android](../PRODUCT.md) masters share [Service Handover](../DESIGN.md). **Settings → Appearance** switches between light and dark and remembers the choice on this device. On first use the app follows the system setting. The [Orchard master](orchard/DESIGN.md) documents a browser-only alternative.

| Design | Visual cues | Impeccable component examples |
| --- | --- | --- |
| [Service Handover](../DESIGN.md) | Warm ivory, plum app bar, Hanken Grotesk and violet actions | [Android sidecar](../.impeccable/design.json) |
| [Orchard](orchard/DESIGN.md) · Concept | Pale blue, deep teal, Bitter titles, pear selection and larger times | [Orchard sidecar](orchard/.impeccable/design.json) |

## Compare the designs

Open [the comparison](../prototype/index.html) locally or run `python3 -m http.server 8000 --bind 127.0.0.1 --directory prototype` and visit [localhost](http://127.0.0.1:8000/). Use the task menu to set up both panes. Try either pane independently. Reset restores the sample records. On narrow screens scroll to the second design.

These browser examples illustrate hierarchy and interactions with sample data. They never contact the API. The native app owns permissions, validation, offline work, camera access and actual approvals. The sample walkthrough simulates a camera with the Casa Maré photo and a four-second pan across that same image. It never records a visitor. The app enforces sequential steps, required evidence and server confirmation. Use [the Android build instructions](../README.md#run-the-workspace-locally) to verify the implementation.

## Role flows

| Android role | Master design | Requirements | Flows |
| --- | --- | --- | --- |
| Admin | [Jobs and dispatch](roles/admin/DESIGN.md) | [Admin requirements](roles/admin/REQUIREMENTS.md) | [Admin flows](roles/admin/FLOWS.md) |
| Worker | [Visits and claims](roles/worker/DESIGN.md) | [Worker requirements](roles/worker/REQUIREMENTS.md) | [Worker flows](roles/worker/FLOWS.md) |
| Owner | [Properties and approvals](roles/owner/DESIGN.md) | [Owner requirements](roles/owner/REQUIREMENTS.md) | [Owner flows](roles/owner/FLOWS.md) |
| Inspector | [Checks and findings](roles/inspector/DESIGN.md) | [Inspector requirements](roles/inspector/REQUIREMENTS.md) | [Inspector flows](roles/inspector/FLOWS.md) |

Apply the [shared access rules](roles/README.md#shared-requirements). Check single and combined examples. Back returns to the previous context.

## Inspection and correction

Follow [Admin assignment](roles/admin/FLOWS.md#schedule-a-visit), [Inspector review and offline recovery](roles/inspector/FLOWS.md), [Worker correction](roles/worker/FLOWS.md#correct-returned-work) and [Inspector verification](roles/inspector/FLOWS.md#verify-a-correction). Check the [Admin handover](roles/admin/FLOWS.md#check-arrival-readiness) and [Owner result](roles/owner/FLOWS.md#review-a-service) separately.

## Finance and claims

Compare the [Worker receipt](roles/worker/FLOWS.md#request-supplies-or-a-repair) with [Admin claim review](roles/admin/FLOWS.md#handle-a-claim). Check a [posted charge](roles/owner/FLOWS.md#check-a-charge) and a [pending spending request](roles/owner/FLOWS.md#decide-a-request) as Owner. Inspectors have no financial access.

## Invitations

Follow the [Admin invitation flow](roles/admin/FLOWS.md#invite-a-teammate-or-owner) for Worker, Owner and Inspector. Verify the recipient can paste a link after denying camera access. Both browser examples only preview the selection.

## Job profiles and tasks

Compare [Admin scheduling](roles/admin/FLOWS.md#schedule-a-visit) and [Worker tasks](roles/worker/FLOWS.md#finish-a-task) in both browser designs. Use Android or the web workspace to verify actual dispatch and [assignment timing](api.md#automatic-jobs).

## Guided walkthrough

Use the [Admin reference flow](roles/admin/FLOWS.md#choose-a-walkthrough-reference) and [Worker walkthrough](roles/worker/FLOWS.md#complete-a-walkthrough) together. Repeat with another Worker. Check photo and video playback, retake, permission denial, [offline recovery](roles/worker/FLOWS.md#recover-a-downloaded-job), explicit replacement and arrival readiness.

## Screen map

| Screen family | Design and behavior | Compose source |
| --- | --- | --- |
| Sign-in and invitation | Label inputs, mask passwords, disable incomplete submissions and announce errors. Keep invitation codes private. | MainActivity.kt, DeviceInvitations.kt |
| Workspace | Keep progress below the app bar. Use one column, safe insets, keyboard clearance and system Back. At a smallest device width of 600 dp or above, show the phone and web guidance. | PhoneWorkspace.kt, MainActivity.kt |
| Jobs and handover | Group by day, distinguish downloaded and live work, clear empty filters in one action. A blocked arrival explains the prerequisite. An Admin exception stays explicit. | PhoneJobs.kt |
| Property and activity | Show a recognizable property thumbnail or fallback. Keep activity, income, checklist instructions and job history on dedicated screens. | PhoneProperties.kt, PropertyActivity.kt |
| Job work | Place evidence and completion at the active step. Separate visit, supplies, claims and review actions. Keep pending work visible until confirmed. | JobWork.kt, LiveCapture.kt, JobVisit.kt, JobSupplies.kt |
| Job profiles | Keep rule timing and assignment visible. Group guest stays and staff by property. | JobProfiles.kt |
| Scheduling and templates | Group fields by task. Preserve device time context, prerequisites, access instructions and evidence requirements. | Scheduling.kt |
| Finance | Keep each currency separate. Show the agreement, fee and discussion with the selected entry. | PropertyRecords.kt |
| Stay earnings | Admins and Owners can open the stay from Finance, the property, a linked job or an entry. Label simulated amounts, distinguish bank receipts from the allocation after fees and keep each decision with its permitted photos. | StayWorkspace.kt, PropertyRecords.kt |
| Inspections and findings | Group history and photos with their assignment. Show saved evidence and the sync action together. | PropertyRecords.kt, LiveCapture.kt, WorkspaceModel.kt |
| Worker claims | Select a job by title and property to review supplies and claims. | MainActivity.kt, JobSupplies.kt |
| Spending and approvals | Separate pending approvals from history. Show request context before the owner decides. Keep automatic rules and manual decisions distinct. | Spending.kt, ApprovalRules.kt |
| Chat and notifications | Identify the related record and unread state. Preserve thread context and distinguish device notification permission from property preferences. | Chat.kt, Notifications.kt |

[Browse the Android sources](../android/app/src/main/java/com/revellc/reve). Edit colors and type centrally in PhoneTheme.kt. Update the corresponding master and component sidecar with any change to a reusable rule. Shared task changes belong in this guide and in both examples when represented there.

## Review checklist

1. Use `$impeccable` with the target screen. Read the affected role’s master, requirements and flows, [Service Handover](../DESIGN.md), the [native brief](../.impeccable/surfaces/n-java-com-revellc-reve-phoneworkspace-kt-d629e8e6.md) and the [prototype brief](../.impeccable/surfaces/prototype-reve-android-index-html.md). Load Orchard explicitly for changes to its browser example.
2. Exercise the affected flows in Service Handover on Android. Check both browser examples for shared prototype changes. Inspect light and dark appearance at compact and regular phone widths, including 320 and 390 dp. Increase Android font scale to 1.3. Check titles, long property names, currency, tab labels and keyboard clearance.
3. Confirm that unscheduled work has no time column. For scheduled work, check that the same instant returned as `2026-12-21T19:00:00Z` and `2026-12-21T15:00:00-04:00` sorts and displays identically on Android 11.
4. Check 48 dp touch targets, named controls, focus order, selected states and announcements. Aim for 4.5:1 text contrast and 3:1 for large type. Test empty, loading, error, blocked, ready, pending and offline states where applicable.
5. Run the Impeccable detector on changed prototype files. Review Compose on an emulator or device and capture the result. A browser detector cannot certify a native screen. Record any gap in the PR. This review is manual. The [CI trial](#impeccable-trial) is advisory.

## Impeccable trial

The [Android design trial](../.github/workflows/design-trial.yml) runs on pull requests that touch the phone app, its designs, the comparison prototype or the trial. It has read-only access. Review its job summary separately from the required API, web and Android checks. Production web screens are outside this trial.

On Linux x64 with Python 3 and Google Chrome, run the following from the repository root. Use the same engine and checksum as CI.

```sh
trial=$(mktemp -d)
curl -fsSL https://github.com/pbakaus/impeccable/releases/download/engine-v0.1.35/impeccable-linux-x64 -o "$trial/impeccable" &&
  echo "a11f6e63263cb2f8e7500aea6c1f9a46194a7ed305c2c22054f166c019fb8334  $trial/impeccable" | sha256sum --check &&
  chmod +x "$trial/impeccable" &&
  python3 scripts/design-trial.py "$trial/impeccable"
```

The trial checks a plain heading and a deliberate gradient regression, then scans the shared source. It renders the Admin queue at 390 × 844 in both designs and appearances. A separate Chrome check compares the rendered surface, ink, app bar and primary action colors with the matching master. Missing entry pages, missing Kotlin files and incomplete runs are coverage gaps.

### Findings from the trial

- Replaying [PR #48](https://github.com/reve-llc/reve/pull/48) found 19 Kotlin files and no prototype. The detector missed a gradient in a Compose text brush. It detected the equivalent HTML gradient twice and left the plain heading alone. Count duplicate findings as one issue.
- Replaying [PR #50](https://github.com/reve-llc/reve/pull/50) took 8.8 seconds locally. The shared source produced 11 type-size and eight radius advisories. The 9 px radius appeared in both HTML and CSS. The rendered scans returned no findings. A deliberate change to the dark Service Handover app bar appeared only in the separate color comparison.
- Keep this check advisory for browser changes. The source scan combines designs, so a value used by one design may fall outside the other's scale. Review each finding in context. Continue native checks for typography, touch targets, navigation, offline state and capture. [Issue #49](https://github.com/reve-llc/reve/issues/49) tracks the experiment.

## Assets and scope

The prototype, listing photos and Hanken Grotesk web font came from the Service Handover working draft associated with [PR #48](https://github.com/reve-llc/reve/pull/48). Android packages the pilot WebP assets, Hanken Grotesk and [its license](../android/app/src/main/assets/licenses). The [prototype assets](../prototype/reve-android/assets) also include [Bitter Bold](https://github.com/google/fonts/tree/main/ofl/bitter) and its license for Orchard. The comparison is separate from the deployed web client.

## Supplies

[Stock.kt](../android/app/src/main/java/com/revellc/reve/Stock.kt) uses the shared choice, field, notice and live capture components. Check the [Worker count and delivery](roles/worker/FLOWS.md#supplies) and [Admin assignment](roles/admin/FLOWS.md#supplies) in both browser examples. In native testing, disconnect after Start work and check retry, reassign, then verify that an old action cannot change the new assignment. Confirm the [Owner decision](roles/owner/FLOWS.md#supplies) and [Accountant reconciliation](roles/accountant/FLOWS.md#supplies) separately.

## Language and layout direction

Put Language beside Appearance in Settings and before the credentials on sign-in and invitation screens. Show the active language in its own script. Mark one choice, including Follow system language. Use the existing secondary control and a list with a 48 dp minimum target. Allow long names to wrap. Mirror navigation for Arabic and keep identifiers, amounts and user writing readable in their own direction. Changing language keeps the current task and drafts open.

Use native resources for labels and quantities. Translate application statuses only when rendering. Never store a localized value in an offline action. Allow Android’s font fallback for characters missing from Hanken Grotesk.

Review Service Handover in light and dark at 320 and 390 dp with 1.3× font size. Check a German action, an Asian script and an Arabic form. Change the Android app language with a draft open. Reopen the app offline, restore a pending finding and retry its upload. Verify identical operation IDs and original evidence. Inspect the browser comparison separately. Its Settings menu models the interaction and navigation, while the sample scenarios keep their example copy.
