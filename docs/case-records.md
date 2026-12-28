# Evidence, repairs and settlement

In **Guest cases**, open a case and choose **Evidence, repairs and settlement**. Use synthetic information for rehearsals. For an external case, verify permission to use the records on the specific channel account and unit. The connecting Admin must still have access to the property and the confirmed unit mapping.

## Link evidence and work

Choose **Link source** to keep a reference to an existing record. The case keeps the source type, identifier, revision at linking, actor, time and case revision. Opening a record checks current access. The source retains the original files, decision history and corrections. The case history keeps earlier inspection and Worker claim links.

| Source | Access and use |
| --- | --- |
| Guest message or attachment | Only the linked, unambiguous, unexpired conversation. Downloads recheck the source attachment grant. |
| Inspection finding | Only inspections on active jobs at this property. A linked inspection photo counts as evidence for a damage claim. |
| Job, Worker claim, property media or Worker receipt | Follow the original job or download permitted evidence. A Worker claim keeps its own resolution and reimbursement. |
| Spending request | Open the request to inspect its current approval, rule evaluation and decision history. |
| Income receipt or journal allocation | Follow the source reference and amount. Only allocations for this property from the connecting Admin's financial records are eligible. Raw bank files are excluded. |

**Approve photo for guest** and **Approve photo for Owners** are independent decisions. Review each image first. The pilot permits property images and inspection photos from passed, returned or corrected findings. Worker-private media, receipts, private correspondence, notes and financial records remain internal. Removing access excludes the photo from subsequent reads. Guest preview shows the files available to the verified conversation. For Direct stays, only a guest complaint linked to that trip can share photos in **My trips**. Host claims remain private to staff and any approved Owners. No external upload occurs.

## Repair and spending

1. Link an existing job or publish a repair or maintenance checklist under **Jobs**. Choose **Schedule a repair** and select a Worker at the property. Enter a short job title and an access window in your time zone. The usual checklist and evidence instructions apply.
2. Choose **Request repair spending** and enter the estimate, reason and quote. Workers can read job details. Owners can read the spending proposal. Leave confidential guest information out of both.
3. Open **Review spending**. Reve applies the existing category rule, currency, agreement, markup and Owner limit. A proposal above the limit waits for the usual decision. This action issues no payment and creates no reimbursement.

## Simulated settlement

The web client checks `canMatch` on the current case. A demo match requires an active simulator. A production case needs a linked stay and [statement access](booking-accounting.md#reconcile-an-authorized-stay) through settlement. A Direct Reve case uses the original native reservation even after unlisting. Verify the matching case receipt in Booking accounting before recording the corresponding recovery or refund. Each case match can support one earned line.


Resolving a financial case with a positive award creates a stable reference of the form `case:<case UUID>`. A host recovery is incoming. A guest refund is outgoing. Both use positive amounts in the case currency. Record only a confirmed synthetic receipt in **Match simulated receipt**. No payment or journal posting occurs here.

For a USD 100.00 approved recovery, matching USD 60.00 leaves USD 40.00 outstanding. A second distinct receipt for USD 40.00 completes the match. Reusing a receipt reference within the same connection, exceeding the outstanding amount or using another currency fails. Repair cost and Worker reimbursement stay separate from the award.

## API

Use the current session and `X-Reve-Profile` for JSON requests. Under `/api/v1/booking/cases/{id}`, GET `/records` returns the Admin's choices, current links, record history, case revision, record revision and any settlement. POST to the same path with `id` (operation UUID), `caseRevision`, `revision` and `action`. Retry the exact command with the original UUID. A stale revision or changed payload requires review.

| Action | Additional fields |
| --- | --- |
| `link` | `kind`, `source` from the available sources |
| `share` or `revoke` | Linked photo `kind`, `source` and `audience` of `guest` or `owner` |
| `repair` | `worker`, `template` (checklist version ID), `title`, `start` and `end` in RFC 3339 |
| `spend` | `kind` of `job`, linked job ID as `source`, `title` (reason), `quote`, `currency`, `amount` |
| `match` | Confirmed synthetic `reference`, `currency`, `amount`. Requires the property simulator. |

Amounts are integer minor units in USD or DOP. For files use GET `/records/{kind}/{source}`. GET `/shared` returns only approved photos to current property Owners. GET `/preview` gives the connecting Admin a simulated guest view. Both return a list of `kind` and `id`. Append `/{kind}/{id}` to the corresponding path to download a photo. All downloads require the appropriate session.

The `guest_case_settlements` view supplies the stable reference, case, property, connection, stay, kind, currency, requested, approved, matched and outstanding amounts. Join `guest_case_matches` by case ID for individual simulated receipts and `guest_case_records` by operation ID for the actor and timestamp. These receipts establish the simulated case balance only. Bank reconciliation must verify its own evidence.
