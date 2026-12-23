# Android design guide

The [Service Handover master](../DESIGN.md) defines the [Android app](../PRODUCT.md) for every role. **More → Appearance** switches between light and dark and remembers the choice on this device. On first use the app follows the system setting. The [Orchard master](orchard/DESIGN.md) documents a browser-only alternative.

| Design | Visual cues | Impeccable component examples |
| --- | --- | --- |
| [Service Handover](../DESIGN.md) | Warm ivory, plum app bar, Hanken Grotesk and violet actions | [Android sidecar](../.impeccable/design.json) |
| [Orchard](orchard/DESIGN.md) · Concept | Pale blue, deep teal, Bitter titles, pear selection and larger times | [Orchard sidecar](orchard/.impeccable/design.json) |

## Compare the designs

Open [the comparison](../prototype/index.html) locally or run `python3 -m http.server 8000 --bind 127.0.0.1 --directory prototype` and visit [localhost](http://127.0.0.1:8000/). Use the task menu to set up both panes. Try either pane independently. Reset restores the sample records. On narrow screens scroll to the second design.

These browser examples illustrate hierarchy and interactions with sample data. They never contact the API. The native app owns permissions, validation, offline work, camera access and actual approvals. The sample walkthrough simulates a camera with the Casa Maré photo and a four-second pan across that same image. It never records a visitor. The app enforces sequential steps, required evidence and server confirmation. Use [the Android build instructions](../README.md#run-the-workspace-locally) to verify the implementation.

## Role flows

| Role | Main destinations in order | Test the handoff |
| --- | --- | --- |
| Manager | Jobs, Properties, Chat, More | Filter by property or Needs attention. Open Staffed check-in → View guest handover. Check the blocking reason, ordered steps and arrival time. Use Schedule job to start from a property. |
| Worker | My jobs, Chat, More | Open Turnover cleaning. Finish the checklist, then return to My jobs and choose **More → Role → Manager** in the prototype. Check that the same arrival is ready. On device, distinguish saved, pending, failed and confirmed work. |
| Owner | Properties, Jobs, Spending, Chat, More | Open a property and its jobs. Review a pending spending request, verify the property and currency, and approve or decline. The decision removes both actions. |

Place the page title opposite Reve in the top bar. Allow two lines and keep the full title accessible. Show it once. Show **More → Role** for accounts with multiple roles. Mark the active role and offer only assigned roles. Choosing a different role opens its home screen. A single-role account has no Role row. In the comparison, check **Single role** to test that case. Opening a detail hides the tabs. Back returns to the previous context. The job filters survive a detail visit. Workers see their assigned jobs. Owners start at Properties and can access automatic approvals through Spending. Manager spending, invitations and checklist templates live in More.

## Invitations

In **More → Invitations**, managers create a Worker or Owner account for one property using the person’s name. Show the one-time QR code, link sharing and expiry together. Confirm before replacing or revoking access. The recipient chooses **Accept an invitation → Scan QR code** or pastes the link. Keep the paste option available if camera access is denied. Keep email invitations separate. Both browser prototypes only preview the selection.

## Job profiles and tasks

- **Manager** — In More → Job profiles, define which workflow or task to create, the guest offset or calendar schedule, access duration and assignment. Show the job title, timing and assignment in each rule row. Default applies unless the property has a replacement. Under Properties → Automatic jobs and stays, enter guest dates in the displayed time zone, choose a worker per service and optionally replace the workflow. Check an unassigned job with Needs attention and assign an eligible property worker.
- **Worker** — A task opens directly to instructions. Offer optional live photo and video evidence. Keep Back, Done and Job options at the bottom. Verify completion both with and without evidence. A workflow retains its ordered guide and required captures.
- **Owner** — Check assigned property jobs and completion history. Keep scheduling and worker selection with managers.
- **Comparison** — Try Manager · Job profiles and Worker · Task. The browser examples simulate edits and optional captures in memory. Use Android or the web workspace to verify actual dispatch. See [timing and assignment](api.md#automatic-jobs).

## Guided walkthrough

1. **Prepare the route.** Set the order and standing position. Choose exactly one capture for each step, either Photo or Video. Give each action a separate step. Name a physical landmark and a framing cue. For video, include the starting view, direction and end point. For example, “Stand in the terrace doorway. Start on the sofa and pan slowly right to the sea.” Give a new angle its own step.
2. **Choose the reference.** Open a completed job’s checklist as Manager. Review the final attempt for private details. Choose **Set as reference**, confirm a position at every stop, then **Use this walkthrough**. The same property, checklist version and ordered steps share this guide. A new completion leaves it unchanged. Use **Replace reference → Confirm replacement** on another completed job to change it.
3. **Match one stop.** Show the step number, title, standing position and one reference at a time. Fit the entire photo or let the worker replay the video. Keep the directions and example visible with the live feed and the new take. Use the rear camera where available. Offer **Retake** or **Use photo** / **Use video**. Accepting a capture immediately opens the next step. Accepting the final one submits the job for completion. Never ask for an extra confirmation after saving. Pin Back, the current action and Job options to the bottom above system navigation. Scroll the instructions and example independently. During capture and review, keep Cancel or Retake beside the primary action at the bottom.
4. **Handle interruptions.** A first visit uses written guidance. Explain a missing example and offer retry when retrieval fails. Camera denial must never open a picker. Open the three-dot **Job options** menu for job chat, earlier evidence and blocker reporting. Show local saves and server confirmation separately. Android’s **Download job** attempts to cache examples and reports any that still need a connection.
5. **Check the handoff.** Repeat with a different worker. Verify playback, capture, retake, permission denial, offline recovery and a manager replacement. Confirm that the arrival stays blocked until the API accepts completion. Owners retain their service and spending views.

## Screen map

| Screen family | Design and behavior | Compose source |
| --- | --- | --- |
| Sign-in and invitation | Label inputs, mask passwords, disable incomplete submissions and announce errors. Keep invitation codes private. | MainActivity.kt, DeviceInvitations.kt |
| Workspace | Keep progress below the app bar. Use one column, safe insets, keyboard clearance and system Back. At a smallest device width of 600 dp or above, show the phone and web guidance. | PhoneWorkspace.kt, MainActivity.kt |
| Jobs and handover | Group by day, distinguish downloaded and live work, clear empty filters in one action. A blocked arrival explains the prerequisite. A manager exception stays explicit. | PhoneJobs.kt |
| Property and activity | Show a recognizable property thumbnail or fallback. Keep activity, income, checklist instructions and job history on dedicated screens. | PhoneProperties.kt, PropertyActivity.kt |
| Job work | Place evidence and completion at the active step. Separate visit, supplies, claims and review actions. Keep pending work visible until confirmed. | JobWork.kt, LiveCapture.kt, JobVisit.kt, JobSupplies.kt |
| Job profiles | Keep rule timing and assignment visible. Group guest stays and staff by property. | JobProfiles.kt |
| Scheduling and templates | Group fields by task. Preserve device time context, prerequisites, access instructions and evidence requirements. | Scheduling.kt |
| Spending | Separate pending approvals from history. Show request context before the owner decides. Keep automatic rules and manual decisions distinct. | Spending.kt, ApprovalRules.kt |
| Chat and notifications | Identify the related record and unread state. Preserve thread context and distinguish device notification permission from property preferences. | Chat.kt, Notifications.kt |

[Browse the Android sources](../android/app/src/main/java/com/revellc/reve). Edit colors and type centrally in PhoneTheme.kt. Update the corresponding master and component sidecar with any change to a reusable rule. Shared task changes belong in this guide and in both examples when represented there.

## Review checklist

1. Use `$impeccable` with the target screen. Read the relevant master, the [native brief](../.impeccable/surfaces/n-java-com-revellc-reve-phoneworkspace-kt-d629e8e6.md) and the [prototype brief](../.impeccable/surfaces/prototype-reve-android-index-html.md). Load Orchard explicitly for changes to its browser example.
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

The trial checks a plain heading and a deliberate gradient regression, then scans the shared source. It renders the manager queue at 390 × 844 in both designs and appearances. A separate Chrome check compares the rendered surface, ink, app bar and primary action colors with the matching master. Missing entry pages, missing Kotlin files and incomplete runs are coverage gaps.

### Findings from the trial

- Replaying [PR #48](https://github.com/reve-llc/reve/pull/48) found 19 Kotlin files and no prototype. The detector missed a gradient in a Compose text brush. It detected the equivalent HTML gradient twice and left the plain heading alone. Count duplicate findings as one issue.
- Replaying [PR #50](https://github.com/reve-llc/reve/pull/50) took 8.8 seconds locally. The shared source produced 11 type-size and eight radius advisories. The 9 px radius appeared in both HTML and CSS. The rendered scans returned no findings. A deliberate change to the dark Service Handover app bar appeared only in the separate color comparison.
- Keep this check advisory for browser changes. The source scan combines designs, so a value used by one design may fall outside the other's scale. Review each finding in context. Continue native checks for typography, touch targets, navigation, offline state and capture. [Issue #49](https://github.com/reve-llc/reve/issues/49) tracks the experiment.

## Assets and scope

The prototype, listing photos and Hanken Grotesk web font came from the Service Handover working draft associated with [PR #48](https://github.com/reve-llc/reve/pull/48). Android packages the pilot WebP assets, Hanken Grotesk and [its license](../android/app/src/main/assets/licenses). The [prototype assets](../prototype/reve-android/assets) also include [Bitter Bold](https://github.com/google/fonts/tree/main/ofl/bitter) and its license for Orchard. The comparison is separate from the deployed web client.
