# Booking accounting

Use synthetic records for rehearsals. **Booking accounting** uses the existing journal and statement balances. All receipts are simulated. The booking workflow sends no payments or external accounting instructions.

## Reconcile an authorized stay

On the web, the connecting Admin can transcribe an authorized statement for one verified reservation. Direct Reve uses its native trip and original quote. It continues to work after sales stop. External accounts require a currently assigned room with a linked reservation, an active connection and permission to use the statement. Calendar-only blocks, ambiguous assignments and unsupported rooms cannot receive a line.

The operator records the written approval reference and permitted operations per mapping in the corresponding Admin and channel account entry of `REVE_BOOKING_SOURCES`. For example, add this field to that object.

```json
{
  "statements": {
    "<mapping UUID>": {
      "consent": "<approved agreement reference>",
      "operations": ["financial_line.read", "payout.read", "settlement.read"]
    }
  }
}
```

This enables manual entry only. Check the exact rental on Vrbo, the lodging allocation on Expedia and the hotel room on Agoda. Check individual room assignments on Booking.com. A line needs `financial_line.read`. A payout also needs `payout.read`. Matching or correcting a receipt needs all three permissions on the affected stay. Removing a grant stops the corresponding actions. The database retains prior journal entries and the original evidence.

1. In **Booking accounting → Add a financial line**, choose the production stay. Check the stay state, revision and latest quote. Record the stage, source reference and document line under **Statement evidence**. Omit guest and bank details. Check the currency and distribute exactly 10,000 basis points to current Owners.
2. Use **Direct** for the full Direct charge including any guest fees. Use **Gross** for external rent. The server checks the charge against any positive quoted amount and accepts it once per stage. Record a channel service fee as a negative **Fee**. Record the original charge before refunds. Total refunds cannot exceed it at that stage. Use a signed adjustment and new evidence for later corrections.
3. Follow the payout and receipt steps below. Keep production and demo stays in separate payouts. A partial receipt applies in the approved order. The final receipt clears deductions and remaining shares. If permission changes, leave the balance open and ask the operator to verify the grant. To retry a lost response, reuse its operation ID. Recheck a changed reservation before submitting a new line.
4. Check the revision and original evidence in **History**. Evidence for the statement stays with the Admin. Open **Stay earnings** to trace the simulated receipt and allocations. A confirmed payout alone cannot post a journal entry.

The web client includes the selected stay's `mapping` and `revision` inside `booking` and sends the evidence reference in `note` for production `booking.line` commands. Quote changes, guest complaints and cancellations do not create charges, issue refunds or confirm receipts by themselves.

## Rehearse a deposit

1. In Booking accounts, confirm the listing assignment, enable the simulator and select it for `financial_line.read`, `payout.read` and `settlement.read` on each property. Use synchronized reservations. Have Owners confirm agreements in the deposit currency effective on the receipt date.
2. As the connecting Admin, open **Booking accounting**. Enter projected charges, confirmed charges and earned components separately with their own business dates and source references. Enter signed cents and split each line between the current Owners of that property. A 60/40 split uses 6,000 and 4,000 basis points.
3. Propose a payout from earned shares. For a USD 290 deposit, select Casa Maré gross 20,000 and commission −2,000, then Villa Jacaranda gross 15,000, commission −1,500 and refund −2,500. Enter 29,000 as the amount. Review and confirm the simulated payout. This creates no bank entry.
4. In **Reconciliation**, record the simulated booking bank transaction for the same account and currency. Use the net deposit and zero additional deductions. Leave the receipt unposted for matching. In **Booking accounting**, open the confirmed payout and choose the receipt. Check each allocation in History.
5. The property amounts before management fees are USD 180 and USD 110. With 10% and 20% management fees on gross rent, Owners receive USD 160 and USD 80. The USD 50 in management fees plus USD 240 assigned to Owners balances the deposit.

A partial receipt settles components of the same sign in proposal order. The final receipt clears offsets and remaining components. For USD 100 of USD 160, USD 60 remains outstanding until a separate bank transaction arrives. Use a distinct statement reference for each receipt. A supplied bank deduction can corroborate the offsets on a final receipt and is never subtracted a second time.

## Trace a deposit

Open **Stay earnings** on the web or **Finance → Stay earnings** on Android. Search by property or date. The Admin can also search permitted guest names and reservation references. Clear the search and open All stays to compare the full set. On Android, use Back to return to Finance and open Stay earnings again.

For the rehearsal above, the Admin sees USD 290 split across two stays. The Casa Maré Owner sees USD 180 and the Villa Jacaranda Owner sees USD 110. Open a stay to compare the stages by currency. The **After management fees** figure under Bank receipts gives the corresponding USD 160 or USD 80. The stages describe progress through the same booking. Adding them would count revenue more than once.

Follow **Statement entry** to check a fee or allocation and **View reservation** to return. For a refund matched to a claim, follow **Case decision** to check the remedy and any permitted photos. Signed reversals keep corrections visible. A pending sync leaves the last known dates visible. Refresh before relying on them. For unmatched amounts, the connecting Admin can check the proposal, payout and receipt in Booking accounting on the web. This pilot cannot move funds.

## Booking finance API

Send the current profile UUID in `X-Reve-Profile`. `GET /api/v1/booking/finance` returns `{simulated, rows}`. Each row has a stable ID, property, stay, Owner, stage, component kind, date, currency, amount, outstanding balance, management fee and Owner movement. Related rows carry case, payout, statement item, journal, agreement and reversal IDs when applicable. Owners see only their own shares on assigned properties. Only Admin receives external references, eligible stays, unmatched case receipts and payout summaries with conversion evidence.

Use signed integer hundredths of USD or DOP. Group amounts by stage and currency. For unpaid balances sum only `outstanding` by currency. Earned shares show unreserved amounts. Proposed portions carry the reservation in the source currency. Upon confirmation the same portions show as payout rows in the payout currency. Matched amounts reduce the balance. Received rows include signed reversals.

Send Admin commands to `POST /api/v1/finance` with a UUID `operation`. Repeat the original request with the same ID after a lost response. A changed request requires a new ID. A financial `record` includes `reference`, ISO calendar `date`, `currency` and `amount`.

| Action | Fields and constraints |
| --- | --- |
| `booking.line` | Supply `record`, `booking: {stayId, stage, kind, caseMatch?}` and `parts` with an Owner UUID in `owner` and either `percent` in basis points or a positive `amount` per share. Use a unique reference per connection and stage. Stages are `projected`, `confirmed` and `earned`. |
| `booking.payout` | Supply `account`, `record` and `booking: {portions: [{share, amount}]}`. Use earned row IDs with signed amounts in original currency. Include up to 100 shares and reserve only the part needed for this payout. The operation ID identifies the proposal. |
| `booking.withdraw` | Supply the proposal `id` and a reason in `note` to release unconfirmed portions. Keep the original reference in history and use a fresh reference for a replacement. |
| `booking.confirm` | Supply proposal `id` and `booking: {}`. For mixed currencies include `booking.conversion` with positive integer `numerator`, `denominator`, rate `date` and source `evidence`. |
| `booking.match` | Supply the unposted bank item `id` and `booking: {payoutId}`. Use a booking or refund row from the regular statement queue. Historical backfills are excluded. |
| `booking.correct` | Supply a received journal `id`, replacement `owner` on the same property and evidence in `note`. A signed reversal preserves the original agreement and a new entry uses the applicable agreement for the bank date. Closed periods require a separate adjustment. |
| `rule` | Supply `workflow: "booking"`, `account`, `property`, `mode` and `rule: {currency, limit}`. Choose manual review or set `automatic` with a positive limit on the entire transfer. |

Use positive `gross` for platform rent or `direct` for rent collected directly. Enter `commission` for withheld fees, `invoice` for a separate commission bill, `tax` and partial or full `refund` as negatives. Use signed `adjustment` or, on cancelled stays and no-shows, `cancellation`. A positive `recovery` needs a matched host claim. An earned refund can use a guest case match. The match must agree with the stay, signed amount and currency and can be consumed only once.

A rate of 1/60 converts DOP 60.30 to USD 1.01. Each foreign portion rounds to the nearest minor unit with ties away from zero. The converted portions must sum exactly to the payout. Missing evidence leaves the proposal unconfirmed.

Automatic matching requires a confirmed payout with the same normalized reference, account, currency and full amount, settlement access and a sufficient automatic limit on every property. A competing income receipt, missing terms or a partial match leaves the bank row for review. Management fees use cumulative gross rent under each agreement so splitting a receipt preserves rounding.

Run `go test ./server -run TestBookingMoney -count=1` with `REVE_TEST_DATABASE_URL` set to a disposable PostgreSQL database to rehearse the scenarios.

## Reservation quote changes

In the Admin workspace, expand **Reservation quote changes** to compare expected rent by stay and revision. The history uses the agreed Direct amount or a quoted API gross amount from one identified source record. It omits ambiguous sources and unpriced stays. A repeated revision counts once. A move at the original total has zero change. A cancellation or no-show retires the previous expected amount even if the source omits a final price. When currency changes, compare both amounts manually.

These projections never post to the journal or calculate a refund. Use separate evidence for earned rent, penalties, refunds and payout matching. A reservation grant alone gives no production financial access.
