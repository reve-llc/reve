# One workspace, one step at a time

[Design library](../../prototype/index.html) · [Role guides](README.md)

Combined access and navigation ship first. The interactive steps, policy editor, assistant and voice examples are browser simulations. Each comparison pane uses separate sample history in local storage. Reset clears the selected example. Use synthetic input only.

## Navigation

A sign-in opens one workspace. Combine sections from current grants, resolve actions against the relevant property and assignment, and retain the responsible profile in history. List each property, job and conversation once. Admin at Casa Maré does not confer Admin controls at Villa Jacaranda. Independent review follows the person across profiles. Only the system operator can record a property and operation exception.

Show up to three ordered account favorites followed by All and Settings. All lists every available section including favorites. In Settings add, remove and move favorites up. Discard inaccessible shortcuts from display. Allow wrapping, a short visible name and the full accessible name. Keep the same order in a centered desktop bar. Guest uses only public collections and browser trips.

In a workflow replace the brand with permitted actions and progress at the top. Put Back or Retake first, Next, Done or Confirm last, and Cancel where permitted. Keep capture next to the preview. Leave locked sections visible and explain how to continue. Use 48 dp targets and named controls. Announce changed steps, local saves, confirmations and errors. Restore focus after retry. Respect reduced motion.

## Visual and spoken input

Lead with the property or person image. Show an example above live evidence and keep video replay available. A required walkthrough take advances exactly once on acceptance. A receipt instead goes through capture, total and currency check, explicit confirmation and review status. Show a doubtful digit and require correction or verification. Never infer acceptance from confidence. Use counters for quantities, pickers for dates and time, a numeric keypad for price, and pictures with labeled categories and severity for defects. Skip known questions.

Offer Listen for instructions, warnings, questions and summaries. Speak shows the transcript for review. Retry, recapture, tap a choice or use a number if speech fails. Keep typing for conversations and necessary expert corrections. Avoid reading private material aloud without a tap. A simulated Listen shows a transcript. On device stop playback on interruption.

## Workflow policy

Store a version per definition. Snapshot it at start. Validate transitions again on the server when implemented. System Back follows the same rule as the top action.

| Control | Default | Alternatives |
| --- | --- | --- |
| Other sections | Locked | Allow browsing and retain a return point |
| Back | Previous permitted step | Disable or skip irreversible steps |
| Cancel | Clear current step | Disable or exit workflow |
| Pause and end incomplete | Both off | Enable independently, require reason or supervisor approval |
| Retention | Keep saved steps | Discard on authorized exit after warning |
| Resume | Last saved step | Restart on return |
| Blocker | Available throughout | Supervisor releases, with identity and reason recorded |

A device interruption saves the current draft with its origin. Camera denial offers permission recovery. Connection loss preserves the last acknowledged step, queued media and operation identifier. On return verify access, then resume or reconcile a pending submission before allowing retry. A blocker or pending approval survives restart. Only an authorized supervisor can release it. Ending incomplete never signals readiness. In the example, finish a receipt then use Settings to try another exit policy.

## Configuration and memory

Open Settings or Configure schedule. Resolve system, property profile, property, workflow, role and personal scope separately. Require operator authority for system changes, management authority over every affected resource for shared changes and identity for personal settings. The demo uses an illustrative authorized editor. Filter history and linked originals by the same permissions. Recheck before commit and restart review if any instruction changed.

Ask only for missing scope or intent. Show original words beside a summary, affected homes, schedule and exceptions. Compare all applicable active versions before writing. A conflict shows both requests and links to their originals. Keep, replace, narrow to an exception, edit or cancel. Require the editor by default, or the configured original author, delegate, supervisor or both parties. No pending decision changes behavior.

Append immutable versions with author, date, original, summary, scope, resulting values, predecessor and decision trail. Supersede ordinary revisions. Mark replaced rules outdated. Invalidate a remembered exception when either linked version changes. Exclude inactive history from normal answers. Search it for a restore request, show the difference and ask once or permanently. A one-time override expires after its occurrence. Permanent restore appends a version linked to both source and current versions. Never delete intervening records.

## Repeat the browser checks

With Chrome and Node installed, serve the prototype using `python3 -m http.server 8000 --bind 127.0.0.1 --directory prototype`. In another terminal run the following commands from the project root.

```sh
tools=$(mktemp -d)
npm install --prefix "$tools" playwright-core
NODE_PATH="$tools/node_modules" node scripts/check-guided.cjs
```

The check uses a separate browser context per design. It exercises locked navigation, amount validation, supervisor release, interruption recovery, joint approval and one-time restoration. It also completes the walkthrough, debit match, stay request, inspection return and spending decision with synthetic data.
