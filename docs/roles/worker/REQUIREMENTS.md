# Worker requirements

[Master design](DESIGN.md) · [Flows](FLOWS.md) · [Shared requirements](../README.md#shared-requirements)

| Area | Acceptance criteria |
| --- | --- |
| Access | Show assigned jobs, related messages and the Worker’s own claims. A shared example grants no access to the previous Worker’s job. Exclude statements, reservation tools, assignment controls and inspection decisions. |
| Visit | Identify the property, schedule, access instructions and blockers. Record arrival and departure separately from completion. Provide job chat, earlier evidence and blocker reporting in Job options. |
| Task | Allow completion with or without optional live evidence. Keep Done available when the task is otherwise eligible. |
| Workflow | Require one live photo or one live video per step in order. Prefer the rear camera. Never offer a gallery picker or reuse the reference as evidence. Retake leaves the step open. Accept advances immediately and the last acceptance submits completion once. |
| Reference | Show written instructions for a first visit. Explain an unavailable example and offer retrieval retry. The Admin controls reference replacement. |
| Offline on Android | Download job details and attempt to cache examples. Identify missing media. Preserve supported changes across restart. Distinguish local, pending, failed and confirmed work. Confirm discarding unsynced changes. |
| Supplies | Track picked, purchased and delivered quantities separately. Require purchase authorization for eligible items, show the limit and currency and send the receipt for review. Keep repayment distinct from delivery. |
| Correction | Show Request verification only for returned work on the assigned job. A correction leaves the required inspection open until a confirmed pass. |

See [permissions](../../property-workflows.md), [pilot checks](../../limited-pilot.md) and the Android [job](../../../android/app/src/main/java/com/revellc/reve/JobWork.kt) and [supplies](../../../android/app/src/main/java/com/revellc/reve/JobSupplies.kt) screens.

## Check a purchase

After camera denial or failed speech, preserve the step and offer retry. Require confirmation even for a confident reading.

## Supplies

Check daily confirmation including zero, simultaneous claims and online start. Save supported movement updates for retry. Company purchases must never show repayment. See [Storage and fulfillment](../../stock.md).

## Reservation changes

Keep completed visits and late offline uploads available on the original assignment after a stay changes. Withdraw untouched future jobs on cancellation. Preserve prerequisites selected for a manual visit and the inspection it requires. Linking a Worker report to a guest case grants no access to private guest or statement data.

## Language

A language switch must retain pending work, original photo bytes, visit times and retry identifiers.
