# Booking routes, costs and automation

In **Booking accounts**, confirm a unit mapping and choose the policy property under **Routing and costs**. Each property has separate rules for each connection and operation. Only the connecting Admin with current property access may edit these rules.

1. **Compare methods and permissions** shows method health, restrictions, fee basis and grants. An available grant describes permission to route an operation. The relevant domain adapter must also implement it. The simulator uses test records. Delegated API access needs a supported adapter and owner grant. A paired browser needs both documented permission and fresh owner authorization.
2. Routine reads select an authorized free method in order of official API, delegated API, browser, calendar and email. Only supported operations qualify. Select a specific method to pin a route. Losing that grant stops the pinned operation. Source notifications, calendar polling and acknowledgments stay on their original method so they can continue to corroborate each other.
3. The optional **mock channel manager** uses an illustrative price in minor units. No real billing, provider account or connector subscription is enabled. The operator maintains the offer in `booking_offer`. Changing the version, amount, currency or billing basis invalidates prior approval. Review the new terms, check the approval box and approve the exact offer for this property and connection. A paid method can only be selected explicitly. Revoke approval to stop its use. Disconnecting an account withdraws all its approvals.
4. Writes start unassigned. Choose an operation, authorized method and mode. **Manual** waits for an Admin decision. **Observation** only records the proposed outcome. **Assisted** holds the prepared action for explicit approval. **Automatic** requires a positive action limit per UTC day. Unclear inputs, missing grants and exhausted limits escalate without dispatch. A change to a policy invalidates outstanding decisions. Check pending writes against the original method before switching.
5. **Test a guest reply** uses a stable operation ID. The simulator and mock channel manager record local receipts only. The owner browser uses its paired synthetic thread and verifies delivery separately. Repeated status checks never resend. Recent decisions and accepted prices appear in the history.

## Optional production routes

Open **Booking accounts**, choose a production channel account and expand **Beds24** for the confirmed property and unit. The [operator setup](beds24.md) requires a verified binding, an active production method and current permission on the property. Supply the exact price in hundredths of EUR, USD, DOP, GBP, CAD or AUD. Include the billing period, fee basis and any linked channel charges in the terms. The operator must validate the current [account pricing](https://beds24.com/en/pricing/pricing) before making an offer. The pilot price never authorizes these calls.

Check the mapped destination, plan, limitations and shared request cap. Select booking checks and optionally verified notifications. Approve automatic blackout and readback together only if every channel linked to the single-unit room is covered. Review the exact amount and scope, tick the approval box and choose **Approve and enable Beds24**. Review a new offer after changes to access, terms or the destination. Use **Disable Beds24** before switching selections. Neither revocation nor disabling cancels external billing.

Use **Refresh Beds24** to check scan progress and prior decisions. For a stopped notification, first import the matching reservation from verified email or the independent authorized channel API. Check the latest dates and status on the channel, including any amendment after the original notice. Record the exact booking reference and provider receipt only when the independent record agrees. A receipt alone cannot remove a hold. For a blackout, check each channel and record the actual availability in the [reservation calendar](booking-inventory.md). Reconcile before reopening.

## API

Use the current Admin session and `X-Reve-Profile` with `GET /api/v1/booking/accounts/{id}/policy?propertyId={property}`. The result includes the policy revision, offer, accepted terms, effective methods, reasons, proposals and recent audit events. POST to the same URL with the latest `revision` and an action. Successful requests return the refreshed view.

| Action | Additional fields |
| --- | --- |
| `enable_simulator`, `disable_simulator` | None |
| `accept` | Complete current `offer` echoed after explicit Admin consent |
| `revoke` | None |
| `rule` | `rule` object with `operation`, `method`, `mode` and `dailyLimit`. Empty method selects free reads or disables writes. Use zero for reads and nonautomatic modes. |
| `propose` | Stable UUID `id`, synthetic `body` and optional `ambiguous` flag |
| `decide`, `approve`, `decline`, `reconcile` | Existing pilot reply `id` |

## Domain integration

Use `loadBookingPolicy` inside the current transaction and consult `route` when choosing a read method. For writes, pass a trusted `bookingIntent` to `act` with a stable ID, a workflow discriminator, an operation and normalized JSON. The public reply endpoint accepts only the sample reply workflow. Each domain validates its own recipient, evidence, amounts, deadlines and narrower limits before dispatch. The dispatcher receives the persisted request and original method. Enqueue external work durably and return pending until a verified receipt exists. In check mode, inspect the original ID only.
