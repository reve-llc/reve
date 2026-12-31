# Guest requirements

[Master design](DESIGN.md) · [Flows](FLOWS.md) · [Shared requirements](../README.md#shared-requirements)

| Area | Acceptance criteria |
| --- | --- |
| Page loading | Delay fonts, session and delivery settings on phone and desktop. Check that the navigation and inquiry fields stay in place in both delivery modes. Keep the form disabled for submission until the delivery method is known. Preserve edits made while loading. |
| Identity | Keep demo trips available only in the original browser for up to 90 days per conversation. Explain shared-browser visibility. Allow a single-use recovery code for one Direct Reve trip. Deny the old browser, expired or revoked codes, and unrelated trips. Guest access grants no workspace role. Direct Airbnb, Booking.com, Vrbo, Expedia and Agoda guests to the original channel without sharing a Reve session or internal identifiers. |
| Navigation | Keep demo rentals, trips and pilot links out of the public portfolio and contact menus. Preserve direct links for rental testing, existing trips and recovery. |
| Portfolio | Show a single card per property. Resolve all published codes for that property, including older links. Preserve filters on return. Keep sale photos on this site. Show the currency or offer agent confirmation when the price is unknown. Label starting prices with “From” on cards and details. Include a property when its starting price equals the buyer’s maximum. Never present a sale as a bookable stay. |
| Sale photos | A single click on a grid card opens its listing. A double-click on a grid or featured photo opens that exact image full screen. On a listing, one click on the photo opens it full screen even after zooming. Keep arrows, left and right keys, horizontal swipes and wraparound. Fit each new photo. Close, Escape and one browser Back action return to the same page with the last listing photo selected or the collection filters and scroll position intact. |
| 3D view | Resolve the model by primary listing code, including on alternate links. Omit the action when no model exists. Fetch the viewer and model only on request. Support mouse, touch and keyboard, with reset and retry. Close, Escape and browser Back must return to the same listing and selected photo, including during loading. |
| Photo and map zoom | Roll the wheel over the main photo, full-screen photo or office map without clicking to zoom between 1× and 5×. Keep the point under the pointer fixed within the image bounds. Allow page scrolling at the limits. Reset on window resize. Keep the map marker anchored to Plaza Colonial and the zoom button stationary. |
| Featured properties | Keep the active image, name, price, facts and link together. Support manual selection, keyboard navigation and reduced motion. Keep the full collection accessible below. |
| Sorting and filters | Preserve the selected sort and filters on return from details. Keep the first result visible after sorting. Keep sort when clearing filters, including from empty results. Closing without applying discards edits. Keep filter fields inside the dialog at phone and desktop widths. |
| Filter choices | Group houses with villas and apartments with penthouses, including old links. Count each property once under the other selections. Disable unavailable choices. Selecting land or commercial space removes the bedroom constraint. Code lookup accepts aliases and searches the entire collection independently. |
| Multiple floor plans | Match minimum bedrooms and maximum USD price on the same plan. Sort and display the lowest qualifying price and corresponding facts on both card and detail. For COCO TOPIA with 4+ bedrooms include US$725,000 and exclude US$724,999. Omit unconfirmed plan facts. |
| Agency | Make office and agent contact details public. Include the property code in email and WhatsApp drafts from listings. Show the office address and directions. Send office inquiries only on explicit submission. Confirm only after the mail server accepts the message. Keep the draft on error and offer email when direct delivery is unavailable. No booking or trip is created. |
| Search | Accept eligible dates within the next 60 days and a valid party size. Use local property dates with exclusive checkout. Return only published, available homes labeled Direct Reve or Demo for dated searches. Preserve the search when returning from detail. |
| Quote | Distinguish an undated rate from a dated total. Show currency, nights and party size. Require a current quote in one currency before requesting dates. Explain when the dates or price must be checked again. |
| Inquiry and hold | Require a guest name and text for a question. An inquiry holds no dates. A direct request holds the unit for 15 minutes pending a decision. Show expiry and prevent duplicate submissions while saving. Reuse the operation ID for an unchanged retry. |
| Decision | Show confirmation only after acceptance. Keep a request pending while the unit needs Admin review. Decline or expiry releases that hold. Offer another search after decline, expiry or cancellation. No real payment, refund or external message occurs in this pilot. |
| Communication | Show guest messages, confirmed replies, permitted attachments and explicitly shared case photos only. Exclude staff notes and accounting. Reject an optional refund above the quote. Respect the 30-day pilot deadline measured from local checkout midnight. |
| Exit | Confirm ending guest access. Clearing cookies or ending access leaves existing reservations intact. Show a route back to search for an empty trip list. |

See [direct booking rules](../../direct-bookings.md) and [photo disclosure](../../case-records.md#link-evidence-and-work).

## Request a stay by example

Keep the demo hold and messages in the original browser. Offer a picker alongside speech.

## Listing changes

Use published content only. Hide withdrawn stays and their uploaded photos. Reject a stale new request or an inquiry converted to a hold after sales close. Preserve the authorized guest's messages, pending requests, confirmed trips and eligible issue reporting.

Retain the nightly amounts from first contact. Recheck rates and fees separately before holding and accepting. Keep the original dates in the breakdown after an agreed move. Only the guest with access to the trip can see its history here. Exclude staff notes, approvals and provider identifiers.

For Direct Reve, require an unexpired itemized quote at hold time. Keep the original stay until the property accepts a replacement or cancellation. Reject stale revisions and changed quotes. Keep private files scoped to the authorized trip. See [guest access and changes](../../direct-access.md).

## Direct reviews

Restrict reviews to the authorized browser for a completed Direct Reve stay. Preserve the review after unlisting and a verified trip transfer. Show one submitted rating and feedback per stay, with the confirmed reply only. Exclude staff notes and evidence.

## Language

Make the language panel keyboard accessible. Close it on selection, Escape, the close button or a tap outside. Preserve the page and drafts, and return focus to the globe.

Keep property codes, names, locations, dimensions and currencies intact. Show only approved translations and fall back to the published source field. Keep the terms saved for the trip, even after a new publication.
