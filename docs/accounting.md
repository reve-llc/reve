# Property accounting pilot

The service runs inside the existing Go API. All provider calls use the in-process simulator. Do not use simulated payment outcomes as proof of settlement. The cutover decision requires a separate rehearsal with anonymized records.

For reservation charges, split payouts and grouped deposits, use [Booking accounting](booking-accounting.md). Enter the deductions on the reservation and match the net statement amount once.

## Data flow

```mermaid
flowchart LR
  Upload --> Preview --> Review --> History
  History --> ManualPosting
  Statement --> Normalize --> Match
  Match --> Exceptions --> ManualPosting
  Match -->|authorized and supported| Journal
  ManualPosting --> Journal
  Journal --> Statements
  Journal -->|live only| Outbox --> Simulator
```

Use GET and POST at `/api/v1/finance`. Send the current profile and a UUID operation on every mutation. Retrying an identical operation returns the same operation ID. An altered request conflicts. A second deduplication key uses account, currency and normalized reference. Use a stable, globally distinct account identifier. The first importing Admin controls the queue. Every allocation checks membership and identifies the owner. Owners receive their own entries and charge discussions. Only the uploading Admin can download the original source.

A signed amount is the bank movement in hundredths. A rate is in basis points. Use two-decimal currencies such as DOP and USD. Never combine currencies. The agreement in force is the most recent confirmed effective date for this property, owner and currency. A termination blocks further calculations. For a booking enter the net deposit and the positive deduction separately. Management fees apply to gross revenue. Expense markup applies to underlying cost. A 60/40 split of a 10,000 DOP debit at 10% and 20% produces debits of 6,600 and 4,800 to owner funds, credits of 10,000 to bank and 1,400 to management revenue. The journal stores the version, evidence, rate and result. Corrections reverse outstanding lines before replacing allocations atomically. Correct a bank amount with a separately documented offset and replacement. Export the signed journal through Reports as debit and credit columns.

## Historical backfill

1. Create memberships and propose dated terms. Have each owner confirm the terms. Use a separate isolated test database for rehearsal. Keep historical conversations private.
2. Open Migration Center. Pick the source property, financial account and inclusive coverage dates. Register a UTF-8 CSV or the first sheet of an XLSX workbook using the header below. Use ISO dates and stable external references. Negative amounts are debits. Remove grouping separators. Use one row per deposit. For a partial history add a documented opening row.
3. Review extracted rows, date range and existing references. Check conflicts against the source. Upload a corrected file if needed. Approval imports the whole batch atomically. Resume a pending review by reopening the source. Identical references with conflicting values roll back the batch. Approval never schedules a payment, invoice, job or notification.
4. For PDF, image or exported WhatsApp text, check the text and proposed terms against the original. Install Poppler and Tesseract with English and Spanish data for local OCR. Use batches of up to 30 PDF pages. Reve runs OCR on pages that lack a text layer. Split large scans if processing times out. For WhatsApp use UTF-8 text or an 8 MiB ZIP containing a single transcript and uniquely named media. Check missing files. Identify every author as a current property member or an external participant. Confirm the property and approve the source. Only the importing Admin with current access can download the archive or its attachments. Record confirmed terms separately. No conversation enters live chat.
5. In Reconciliation allocate costs by amount or percentage. Select a matching record or supply an evidence reference. Process oldest first. Check each owner statement and compare the sum of bank lines per account and currency with the statement movement. Resolve differences before handoff. For newly discovered earlier history, offset any superseded opening with a separately referenced historical row. Include its original reference in the evidence.
6. Archive a dated export and record the last reconciled date. Begin live manual entry after this date. No live bank connector is installed. Retain the original files and both exports.

```csv
date,reference,currency,counterparty,amount,kind,deduction
2026-12-01,OPEN-01,DOP,Opening balance,12500,opening,0
2026-12-22,DEC-248,DOP,Ferretería Central,-10000,expense,0
2026-12-23,B-112,USD,Booking payout,1940,booking,60
```

## Automation and payments

Start in manual mode. In Automation select the property, account and workflow. Each save creates a new version. Observe bank matches before enabling automatic posting. Compare suggested receipts, counterparties and allocations with manual work. Assisted distribution rules prefill future allocations for a supplier. Enter fresh evidence each time. A unique exact live income receipt or externally settled bill can post automatically in bank mode. Other cases require review. For a missing receipt flag the transaction, contact the supplier and add the evidence before posting. Review ambiguous matches and expired terms manually.

```mermaid
stateDiagram-v2
  Received --> Validated
  Validated --> AwaitingOwner: charge exceeds limit
  AwaitingOwner --> Validated: owner approves
  Validated --> Scheduled: Admin or eligible standing rule
  Scheduled --> Submitted
  Submitted --> Submitted: unresolved response / query status
  Submitted --> Settled
  Submitted --> Rejected
  Settled --> Reversed
  Validated --> External
  Scheduled --> External: before first attempt
  External --> Reconciled: bank match
```

Standing payment rules compare supplier, beneficiary, currency, category, due date, cost and cumulative authorized cost per rule version. A manager can select one or several validated bills for explicit authorization. The scheduler locks queued work, checks status by operation ID before retrying initiation and backs off up to 256 minutes. Mock settlements stay separate from bank matching. Record actual payments with their bank reference before submission. Review unresolved provider status before any intervention. Automatic accounting queues live journal submissions only. The simulator loses in-memory state on process restart and generates stable references from operation IDs.

## Adapter boundary

See [Go interfaces](../server/integration/providers.go). Bank and booking pages return opaque cursors. Test duplicates, delayed rows, outage and partial pages with Simulator. Payment adapters must guarantee durable idempotency and status lookup after ambiguous responses. Accounting adapters must persist a stable external reference, validate acknowledgments and return status after retries. Document extraction and conversation parsing are independent of those providers.

Before enabling any future DGII adapter, obtain validation from the chosen approved accounting platform and the accountant. Map legal entity, tax ID, customer fiscal identity, currency and tax breakdown. Store the platform document ID, electronic fiscal reference, timestamps, acceptance or rejection details and linked correction references. Reconcile every submission with its remote status. Never reissue after an unknown response. Keep private credentials outside journal data. No live fiscal submissions are implemented.

## Rehearsal

Run `go test ./...` with REVE_TEST_DATABASE_URL set to a disposable PostgreSQL database. TestPropertyAccounting covers synthetic imports, isolation, markups, reversals and payments. Build the standalone preview with `cd web && npx vite build preview --base ./` and copy the repository prototype directory into the output as phone. The preview keeps sample edits in memory.

Before rollout, replay a representative anonymized month twice. Compare balances with the original statements down to each cent, check payment instructions and journal duplicates, and sample the entire source-to-agreement chain. Measure manual time including exception handling and review. Target under 20 hours, 90% automatic reconciliation of routine items, zero duplicates or rekeyed historical imports, and 100% traceable charges. Synthetic tests cannot establish those metrics.

## Cutoff, publication and payment controls

**Historical** is the default for a registered file. The live checkbox is for a current CSV or XLSX statement after the cutoff. The system freezes this choice on upload and sorts the approved batch by business date. Review duplicate reference warnings before approval. For a new source in a locked period, preserve the old document and enter a documented adjustment in the first open period. A conflicting duplicate aborts the import.

Under **Reports → Verify balance and publish statements**, choose one account, currency and inclusive cutoff. Enter its bank balance and supporting reference. Include the documented opening in the account history. The close requires all rows through the cutoff to be posted and the signed total to agree exactly. Publication stores the period opening, fees, movement and journal IDs by owner and property. Accounting shows those snapshots separately from the running balance. A close locks the account and currency through that date for every Admin. After a handover, Reports includes the previous Admin’s posted bank lines. Each Admin must post their own pending rows. The publishing Admin needs access to every property on the statement. Close a storage account after the last issue for the day.

For a live external payment that covers several invoices or settled across multiple bank rows, use **Reconciliation → Match external payments to invoices**. Choose one supplier, account and currency. Verify the ordered selections and evidence. An invoice with a recorded bank reference must match that debit, including when you select several invoices. The combined amounts must agree exactly, and all invoices must be eligible and owner-approved. Fees round cumulatively within each invoice. Failure rolls back all selections.

For a fixed monthly bill, choose a due day from 1 through 28 and enter an end date. Each occurrence gets a distinct invoice reference and repeats validation. Changing the agreement or encountering a duplicate invoice reference suspends that series. Check **Recent decisions** for the affected reference. An expired or replaced standing rule, lost membership or superseded terms hold a scheduled payment before its first submission. Resolve the hold with the supplier and Admin before recording an external payment. After an ambiguous submission, resolve the existing operation through provider status.

To rehearse incremental synchronization, use **Automation → Bank simulator** twice. The first page replays one deposit, the second delivers an older refund. Each cursor commits with the mock records in separate tables. Further requests leave the two rows unchanged.

Use **Overview → Property timeline** to search assigned properties by actor, action or record ID. Expand a row for the person and source reference. The timeline combines accepted job operations, inspections, chat references, claims, spending, reimbursements, income revisions, agreements, invoices, journal entries and statements. Open the original record for private evidence. Provider outcomes and rule versions also appear under **Recent decisions**.

Opening balances, owner transfers and refunds appear separately from income after booking deductions. Reversals reduce the original subtotal. An external settlement stays reserved until the bank entry posts. Check the current outstanding amount before using a prior period balance.

### Correcting evidence

In an open period, use **Correct allocation** and include every split you want to keep. A successful replacement releases removed receipts and spending approvals for another bank row. A failed replacement keeps the previous matches. Each receipt can cover only one allocation. For separate purchases on one debit, supply each approved request on its own split.

When a saved distribution omits an externally paid invoice, enter the exact invoice reference as evidence on the matching allocation or use **Match external payments to invoices**. Keep a recorded payment on its bank reference. If a grouped invoice without a recorded reference was applied to the wrong debit, reversing the full invoice leaves it settled and available for matching to the correct debit. Do not pay it again. An invoice spread over several debits cannot be reversed one debit at a time.

### Posting repeated history

In a historical CSV or workbook preview, review all rows for each counterparty and transaction kind. Assign a property, owner and category only if all rows in that group use that allocation. Approval posts each new row in date order with its own reference and date-effective terms. An invalid mapping or missing agreement rolls back the batch. Existing identical rows are skipped. Leave any split or uncertain group on **Review individually** and allocate it in Reconciliation. These mappings apply only to this approved source.

### Live match references

For **bank** matching, record a receipt with the payout reference, currency, gross amount and deposit date. On the bank row use the net amount and separate deduction. A unique receipt can cover one deposit. For **expenses** matching, use the approved spending request ID as the bank reference. Worker reimbursements additionally require the paid receipt and local payment date. The engine checks the full agreed charge before posting. Choose observation mode first and compare the candidates. Ambiguous references or amounts require review. A distribution saved for a counterparty only suggests allocations, because a repeated payee alone cannot establish approval.
