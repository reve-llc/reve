---
name: Reve · Accountant
description: Verify source documents and reconcile the property ledger.
---
# Accountant master design

[Role index](../README.md) · [Requirements](REQUIREMENTS.md) · [Flows](FLOWS.md)

This is a design for work performed with existing Admin permissions. Start in Reconciliation with unmatched debits grouped by property and currency. Offer Finance, Spending and Reconciliation as favorites on web. Android uses Service Handover with Finance first. Use All for administration.

Show an upright receipt with vendor, reference, service date and total. On desktop pin it beside the candidate list. On phones show the document above the selector. Align figures by decimal place. Show the original currency on every row. Keep any difference and its reason beside the affected allocation. Use a separate confirmation screen with the property, bank line and proposed journal before posting. Keep adjustment history attached to the entry.

[Try the simulated bank match](../../../prototype/reve-android/index.html?scene=audit)

## Supplies

In Supplies, show company expenses with vendor, receipt, currency and masked payment details. Keep the property issue in Finance. See [Storage and fulfillment](../../stock.md).

## Reservation quotes

Keep the Admin's **Reservation quote changes** separate from the settled lines in Finance. Preserve each currency in the history and flag changes of currency for comparison.

## Booking statements on web

On web, show the production assignment, revision, statement permissions and charge before the Owner split. Show the document reference and revision on the saved line.

## Language

Use localized headings and amount formatting. Keep currencies, references and ledger entries unchanged.
