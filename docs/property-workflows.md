# Property operations and permissions

Use the signed-in profile for every action. Admin is the label for the existing `manager` identity. A profile needs current membership of the property. Worker and Inspector views also require assignment. The table describes the operating model. See the pilot boundaries below for actions that still need manual coordination.

| Action | Admin | Worker | Owner | Inspector |
| --- | --- | --- | --- | --- |
| Maintain properties and staff | Coordinate | — | View own property | — |
| Send email, QR or link invitations and revoke devices | Assigned properties | — | — | — |
| Switch roles | Assigned profiles | Assigned profiles | Assigned profiles | Assigned profiles |
| Define checklists, assign jobs and schedule work | Manage | — | Request | — |
| Access instructions, jobs and captures | Assigned properties | Assigned jobs | Own properties | Inspection context only |
| Perform work and attach evidence | Review | Assigned jobs | View results | Inspect only |
| Report maintenance | Report | Report | Report | Assigned inspections |
| Assign or require an inspection | Manage | — | — | — |
| Record severity, findings and photographs | Review | Correction evidence | View results | Assigned inspections |
| Return or pass work | — | — | — | Assigned inspections |
| Request verification after a return | — | Assigned job | — | — |
| Message inspection team | Assigned properties | Assigned job | Results only | Assigned inspection |
| Property and job chat | Coordinate | Assigned job | Own property | — |
| Property notifications and approval preferences | — | — | Configure | — |
| Enter spending requests and claims | Manage | Own claims | Request | — |
| Decide owner spending and confirm terms | Propose | — | Own property | — |
| Purchase, submit receipts and obtain reimbursement | Review and repay | Own authorization | View charge | — |
| Record income and corrections | Manage | — | View | — |
| Register private documents, statements and history | Importing Admin | — | — | — |
| Allocate and reconcile shared bank and card transactions | Manage | — | Own allocation | — |
| Authorize payments or configure automation | Manage | — | — | — |
| Review statement and discuss charge | Assigned properties | — | Own allocations | — |
| Correct and export journals | Manage | — | View own correction | — |

## Handoffs

```mermaid
flowchart TD
  Property --> AssignOwner --> ConfirmTerms --> ImportHistory --> VerifyBalances --> Activate
  Report --> Assess --> Quote --> Approve --> Assign --> Repair --> Inspect
  Checkout --> Clean --> Inspect
  PreventiveSchedule --> Assign
  Inspect -->|return| Correction --> Inspect
  Inspect -->|pass| Release
  Release --> CheckIn
  Repair --> Expense
  Shortage --> CheckStorage --> Replenish --> Deliver --> Verify
  CheckStorage --> PurchaseAuthorization --> Purchase --> Receipt --> Validate --> Repay
  Repay --> Reconcile
  Expense --> Reconcile
  Reconcile --> Statement
  Statement --> Question --> EvidenceReview --> Discuss --> Resolve
  Resolve -->|adjust| Reversal --> Replacement --> Statement
```

A required inspection remains a separate block on the linked cleaning gate through **assigned → returned → corrected → passed**. The Inspector may also pass assigned work directly. A Worker correction alone cannot release the block. An inspection does not change job completion, pay a bill or create a journal entry. Store photographs and findings on the inspection. Messages stay within the inspection team. Use the existing scheduling workflow for preventive recurrence and follow-up repairs.

## Trace a record

* Start with property activity for received income and service completion. Open the job for work history, attempts, supply claims, receipts and discussion.
* In Inspections use the job title, Inspector, recorded author and timestamp to trace checks and corrections. Replayed operation IDs cannot create a second finding.
* In Accounting open the allocation for evidence, amount, applied percentage, agreement version and discussion. In Overview use the event ID, timestamp and rule version to investigate automatic decisions. Trace original uploads in Migration Center.
* During monthly review collect the account statements, reconcile each source, resolve exceptions, compare currency totals and retain a dated journal export. Follow the [accounting runbook](accounting.md) for historical safeguards and matching.

## Pilot boundaries

Admin can search the combined property timeline under Overview. Open each workflow for its full history and evidence. Staff still coordinate onboarding, quotes, disputed-charge resolution and preventive follow-up scheduling. Inspection maintenance reports are notes on the relevant inspection. Staff must create the corresponding operational follow-up. Inspector communication uses the inspection thread and refresh. General workspace notifications, financial records and unrelated media remain inaccessible. Android caches assigned inspections after the first online visit and retries queued findings on the original account. Browser examples use synthetic records and simulated evidence.
