# Accountant requirements

[Master](DESIGN.md) · [Flows](FLOWS.md)

- Recheck Admin authority per property, file and posting. An Accountant design adds no new role or grant.
- Keep raw imports private. Require an explicit check after uncertain OCR. Provide spoken correction, numeric entry and a new capture.
- Show gross, fees, property share and unapplied amount in the source currency. Never net different currencies. Prevent a duplicate match and refuse to close a period with unexplained differences. Check the full account balance and apply the cutoff across Admins.
- Preserve the original document and approver. An approval cannot also represent a transfer. Apply independent reimbursement review unless the operator records a property exception.
- On lost confirmation retrieve the journal by operation before retrying. A local draft cannot change a balance.

## Supplies

Check that the original purchase and the approved issue reconcile once. Preserve FIFO unit costs, cash history and separate personal reimbursements. See [Storage and fulfillment](../../stock.md).

A change in expected rent must leave earned income, refunds, fees and payouts untouched until separate evidence supports a posting. Keep the Admin's detailed quote history outside Owner reports.

## Booking statements on web

Recheck permission for every stay in a grouped payout. Keep statement references private. Block duplicate charges, stale revisions, excess refunds and mixed demo and production payouts. Settlement stays simulated.

## Language

Language changes cannot alter minor units, allocation totals, reconciliation identifiers or account access.
