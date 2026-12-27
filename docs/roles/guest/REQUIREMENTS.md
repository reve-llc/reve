# Guest requirements

[Master design](DESIGN.md) · [Flows](FLOWS.md) · [Shared requirements](../README.md#shared-requirements)

| Area | Acceptance criteria |
| --- | --- |
| Identity | Keep demo trips available only in the original browser for up to 90 days per conversation. Explain shared-browser visibility. Do not promise email recovery or cross-device transfer. Guest access grants no workspace role. Direct Airbnb, Booking.com, Vrbo, Expedia and Agoda guests to the original channel without sharing a Reve session or internal identifiers. |
| Search | Accept eligible dates within the next 60 days and a valid party size. Use local property dates with exclusive checkout. Return only published, available demo homes for dated searches. Preserve the search when returning from detail. |
| Quote | Distinguish an undated rate from a dated total. Show currency, nights and party size. Require a current quote in one currency before requesting dates. Explain when the dates or price must be checked again. |
| Inquiry and hold | Require a guest name and text for a question. An inquiry holds no dates. A direct request holds the unit for 15 minutes pending a decision. Show expiry and prevent duplicate submissions while saving. Reuse the operation ID for an unchanged retry. |
| Decision | Show confirmation only after acceptance. Keep a request pending while the unit needs Admin review. Decline or expiry releases that hold. Offer another search after decline, expiry or cancellation. No real payment, refund or external message occurs in this pilot. |
| Communication | Show guest messages, confirmed replies, permitted attachments and explicitly shared case photos only. Exclude staff notes and accounting. Reject an optional refund above the quote. Respect the 30-day pilot deadline measured from local checkout midnight. |
| Exit | Confirm ending guest access. Clearing cookies or ending access leaves existing reservations intact. Show a route back to search for an empty trip list. |

See [direct booking rules](../../direct-bookings.md) and [photo disclosure](../../case-records.md#link-evidence-and-work).

## Request a stay by example

Keep the demo hold and messages in the original browser. Offer a picker alongside speech.

## Listing changes

Use published content only. Hide withdrawn stays and their uploaded photos. Reject a stale new request or an inquiry converted to a hold after sales close. Preserve the original browser's messages, pending requests, confirmed trips and eligible issue reporting.

Retain the nightly amounts from first contact. Recheck rates and fees separately before holding and accepting. Keep the original dates in the breakdown after an agreed move. Only the guest with access to the trip can see its history here. Exclude staff notes, approvals and provider identifiers.
