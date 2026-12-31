# Inspector requirements

[Master design](DESIGN.md) · [Flows](FLOWS.md) · [Shared requirements](../README.md#shared-requirements)

| Area | Acceptance criteria |
| --- | --- |
| Scope | Limit records, evidence and messages to assigned checks. Exclude the general job queue, property browsing, guest records, claims, balances, approvals and payment actions. |
| Decision | Require a note. Offer minor, major and critical severity. Support a photo. Only an assigned or corrected inspection can pass or return. Disable submission while saving. |
| Return | Keep the finding and photo with the assignment. Wait for a Worker correction before offering another decision. Allow repeated return and correction cycles. |
| Gate | Keep a required check blocking until the server confirms a pass. A pass satisfies only this inspection. It cannot complete cleaning, release other prerequisites or post a charge. |
| Offline on Android | Support previously loaded assignments. Retain the finding and evidence through restart. Preserve JPEGs up to 8 MiB and reduce larger captures before saving. Display portrait photos upright. |
| Sync | Show local status and retry until confirmed. Automatic and manual retries must produce one history entry. A late acknowledgement must leave a newer pending finding intact. On web reject JPEGs over 8 MiB with a clear error. |
| Maintenance | Keep a maintenance report on its inspection. Staff coordinate a follow-up job separately. Sending a message or reporting maintenance leaves the decision unchanged. |

See [inspection permissions and handoffs](../../property-workflows.md) and [Android inspection records](../../../android/app/src/main/java/com/revellc/reve/PropertyRecords.kt).

## Check the terrace

Keep entry blocked on return. Use a different reviewer for the person’s own work unless an operator exception applies.

## Language

Persist the same severity code, operation identity and evidence across app-language changes.
