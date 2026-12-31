# Owner requirements

[Master design](DESIGN.md) · [Flows](FLOWS.md) · [Shared requirements](../README.md#shared-requirements)

| Area | Acceptance criteria |
| --- | --- |
| Access | Limit records to assigned properties and the Owner’s allocations. Exclude other Owners’ shares, raw bank imports, staff-only correspondence, Worker reimbursement controls and private guest records. |
| Service | Show job history, permitted evidence, activity and inspection results. Leave scheduling, assignment and reference changes to Admins. Only the Inspector can pass or return work. |
| Finance | Never aggregate currencies. Show the applied rate and agreement with a charge. Attribute a reversal to its original subtotal. Allow discussion of a posted entry, confirmation of proposed terms and approval of eligible outstanding charges. |
| Approvals | Allow a decision only on a pending request. If the charge uses a confirmed agreement, only the Owner on that agreement sees and decides the request. A terminated agreement adds no markup. After confirmation replace both actions with the result and retain history. Preserve a failed decision as unconfirmed until refreshed. Keep spending approval separate from payment and charge approval. |
| Rules | Scope automatic approvals to property and currency. A matching category rule takes precedence over the general limit. Test below, at and above the limit. Only amounts below the selected limit qualify under that rule. |
| Stays | Show occupancy, dates, channel and status history without guest names, private conversations, external references or reservation controls. Show production occupancy read only and label simulated earnings. Show only permitted case evidence. |
| Listing import on web | Require a current provider grant, matching Owner and explicit authorization for one offline listing report. Allow revocation. Keep new IDs pending Admin review. |
| Notifications | Respect property preferences independently of device permission. Recheck access when opening a notification. Denied Android push must leave the in-app inbox usable. |

See [permissions](../../property-workflows.md), [approval rules](../../../android/app/src/main/java/com/revellc/reve/ApprovalRules.kt), [accounting](../../accounting.md) and [stay earnings](../../booking-accounting.md#trace-a-deposit).

## Decide a repair

Require an explicit decision and independent review of a request created by the same person.

## Supplies

Check automatic and manual approval of a storage issue. Keep staff balances, payment references and private receipts out of the Owner workspace. See [Storage and fulfillment](../../stock.md).

## Booking statements on web

For a grouped receipt on web, show only the current Owner’s allocations on assigned properties. Withhold provider references, private statement evidence and other shares.

## Language

Changing language preserves the decision, original currency, supporting records and property access.
