# Admin requirements

[Master design](DESIGN.md) · [Flows](FLOWS.md) · [Shared requirements](../README.md#shared-requirements)

| Area | Acceptance criteria |
| --- | --- |
| Access | Display **Admin** for `manager`. Limit coordination to current properties. Check connection ownership for private guest records. A delegated review permits internal follow-up and drafting. Only the connecting Admin can assign or publish that response. Check access again when opening a linked record. |
| Invitations | Offer Worker, Owner and Inspector for one property. Keep email separate from one-time device links and QR codes. Confirm replacement or revocation. The comparison never issues credentials. |
| Dispatch | Support manual jobs and rules triggered by guest stays or calendar times. Inherit Default unless the property overrides it. Show unassigned jobs, restrict assignment to eligible staff and preserve filters after Back. |
| Walkthrough | Require exactly one live photo or video per workflow step. Choose the final attempt of a completed visit and confirm each position. Restrict reuse to the same property, checklist version and ordered steps. Keep the reference until explicit replacement. |
| Readiness | Show each unmet prerequisite. Only confirmed completion and any required pass satisfy the corresponding gate. Keep any permitted Admin exception explicit. An Inspector decides the inspection. |
| Claims | Keep supply, repair and service requests tied to the job. Distinguish storage, purchase authorization, receipt review and reimbursement. Suppress job scheduling and spending for claims handled in Supplies. Keep a technician’s open repair available for completion. Route spending to the Owner or an applicable approval rule. |
| Finance | Separate opening balance, transfers, refunds, net income, expenses, fees and outstanding charges. Apply reversals to the original subtotal. Separate approval, posting, reconciliation and payment. Preserve references and evidence through corrections. |
| Booking operations on web | Show mapping, local dates, conflicts, sync alerts, routing limits and outstanding decisions. Restrict proposals and actions to authorized methods. Check an uncertain receipt before retrying. Verify closures by listing and local night. Require Admin approval on affected units until all linked accounts reconcile. Keep occupied dates blocked even with approval. Keep simulated amounts and deliveries labeled. Separate production and synthetic units and grants. Show progress independently for Calendar, Email and the optional API. Allow the connecting Admin to compare saved sources and receipts for each assigned property. Distinguish a completed comparison with findings from a clean comparison. Keep open calendar reviews visible after a successful retry. Group repeated alerts by unit, listing, cause and dates. Require fresh calendar evidence and a clean comparison on all linked accounts before restoring the configured policy. Show who acted and when without exposing private evidence. Confirm forwarding address replacement or revocation. Keep relay tests separate from verified notices and raw messages private. |
| Paid access on web | Bind the exact price, billing basis, limits, destination and operations to a single production assignment. Require a fresh decision after a change. Stop paid work on disable. Preserve independent free sources, dispute protection and approval history. Verify every downstream closure separately. |
| Provider setup on web | Support independent free methods without enabling paid access. Reuse only verified, unambiguous physical assignments. Require review of unconfirmed, conflicting and pooled room IDs. Reject stale previews and cross-property unit IDs. Keep guest history at its original assignment, protect disputed dates and recheck authorization on replay. |
| Airbnb host guide on web | Scope drafts, guest notices and receipt checks to the confirmed mapping and connecting Admin. Require independent confirmation and an exact UID for an anonymous block. A guest name never links a stay. Reject duplicate starts, unresolved reassignment and mismatched receipts. Track status without automating the provider site. Keep disputed stay changes protected through verification and reconciliation. |
| Booking.com host guide on web | Keep room references, rate plans and quantities distinct. Hold unverified pre-booking replies. Show OTA acknowledgment separately from B.XML retrieval. Require a room-specific comparison before accepting a status. Direct the Admin to the Extranet for each unavailable operation. |
| Vrbo host guide on web | Require an inbox check when accepting or declining a request. Allow a creation reference for a new reservation. Prevent pre-approval from holding dates. Check current manual permissions per rental. Match listing, thread and delivery before retrying. Require verified checkout, eligible deposit amount, inspection evidence, filing window and submission rights for damage recovery. |
| Expedia host guide on web | Protect candidate rooms when allocation is unresolved. Keep room stays independent on amendment, cancellation and replay. Verify each grant, plan, model, occupancy and currency for the selected allocation. Keep an uncertain rate or message pending until checked. |
| Agoda host guide on web | Check property, room, plan and currency. Keep booking retrieval and supply changes independent of messaging. Hide revoked conversations, associated drafts and files. Require a writable thread for replies, text with attachments and verified receipts for changes. |
| Guest records on web | Keep staff notes, receipts and private files internal. Approve eligible photos independently for Guests and Owners. Separate case decisions, settlements, repairs and Worker reimbursement. |

See [permissions](../../property-workflows.md), [automatic jobs](../../api.md#automatic-jobs), [accounting](../../accounting.md), [booking policy](../../booking-routing.md) and [case evidence](../../case-records.md).

## Resolve a schedule conflict

Changing a source invalidates its exception. Verify original author, joint and supervisor approvals before confirmation.

## Supplies

Enable counts only after initialization. Test shared storage access, a partial reassignment, an overdue task, a readiness exception and independent cash review. See [Storage and fulfillment](../../stock.md).

## Property listings on web

Use only the connecting Admin's current properties, mappings and permissions. Preview shared details before copying. Save incomplete revisions privately. Verify public photo ownership and keep job, guest and claim media separate. Reject stale updates, cross-property references and retries during an uncertain creation. Require the exact listing, unit, observed state and receipt for a manual transition. Keep each channel independent and retain existing stays and communication after sales close.

## Nightly pricing and stays on web

Respect the local checkout boundary, expiry, every remaining hold and each plan's field grants. Never convert a currency implicitly. Require the exact receipt after an uncertain send. Reject a competing rate write across allocations of one plan. Check the current sales state, dates, quote, deadline, revision and approval before starting an applicable action. Keep incoming changes, guest history, rental adjustments and service jobs idempotent. Owners retain read-only occupancy.

## Guest inbox on web

Keep pre-booking questions separate from occupancy. Recheck the connecting Admin, original mapping and current message and file permissions on search, detail and download. Preserve authorized history after checkout and unlisting. Bind an outbound operation to the original recipient, thread, window and approved mode. Require fresh approval after a change. Keep unverified results visible until an exact receipt or verified manual outcome is recorded.

## Direct Reve on web

Require the operator-approved Admin, property and existing production unit before opening sales. Reject simulator and paid methods on that account. Recheck shared availability and terms at each decision. Preserve independent closures, require approval during uncertainty and retain service after unlisting. A question schedules no work. Confirm once, preserve the original until a change is approved, and record native replies against the same private conversation. Settlement remains simulated.

## Post-stay work on web

Recheck the original assignment, active source and each manual permission on external reviews and cases. Only synthetic reviews allow delegated drafting. Block repeat receipts and new responses to confirmed reviews. Keep outstanding channel actions available for verification after a deadline, review edit or stay amendment. Require a linked stay for a Direct financial award and limit guest photo sharing to that trip’s guest complaints. Check revised stays and applicable deposit limits before submission. Keep private evidence with the authorized source. Preserve the same jobs and offline evidence after replay and report changes to staff availability.

## Language

Changing a listing field makes translations of that field stale. Only reviewed content from the approved revision reaches guests. Never expose a private source snapshot.
