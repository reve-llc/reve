---
name: Reve · Admin
description: Coordinate visits, staff, stays and property finances.
---

# Admin master design

[All roles](../README.md) · [Requirements](REQUIREMENTS.md) · [Flows](FLOWS.md)

## Overview

Start with the day’s work. An Admin should be able to identify a blocked arrival, find the dependency and assign the next person without losing the property or date. Put setup and financial review on their own screens.

## Layout

Use [Service Handover](../../../DESIGN.md) in light and dark on Android. Suggest **Jobs · Properties · Finance · Chat** as favorites. Use All and Settings for other destinations. Give the date and **Schedule job** the first row when they fit. Wrap the action below the date on narrow phones. Follow with property and attention filters, then the queue grouped by day.

On the [web workspace](../../../web/src/workspace-routes.tsx), start at **Maintenance** (Jobs). Use **Communications** for team chat. Keep Guest inbox, Guest cases, Guest reviews and Booking accounting separate. Properties leads to the reservation calendar and Booking accounts. Inspections, Spending and Invitations have direct navigation.

## Components

| Screen | Reading order and action |
| --- | --- |
| Jobs | Reserve at least 43 dp for scheduled times. Omit the column for unscheduled jobs. Place title above property and status, then claim count. Make the whole row open the job. Show unassigned work in **Needs attention**. |
| Guest handover | Put property and arrival above the blocking reason. Connect checkout, cleaning and check-in vertically. Show any required inspection with the work it gates. Give only actionable steps a chevron. |
| Properties | Use thumbnail or fallback, then name. Separate activity, income, jobs, checklist instructions and **Automatic jobs and stays**. Keep staff and guest dates with their property. |
| Schedule job | Group type and instructions, time and access, worker, prerequisites and evidence. Show the time zone. Distinguish a task from an ordered workflow before choosing a template. |
| All | Group Inspections, Spending, Invitations, Job profiles and Checklist templates. Show role, property and expiry beside invitation sharing. In each profile row show title, trigger, timing and assignment. |
| Job review | Keep visit history, evidence and claims distinct. Show the final attempt and standing positions before changing a reference. Present spending and follow-up actions beside the originating claim. |
| Finance | Group by currency. Expand a posted entry for its reference, fee, agreement, evidence and discussion. Link Stay earnings from the property, linked job, Finance and related entry. |
| Chat | Identify the record and audience before the first message. Keep job, property and inspection discussions distinct from guest correspondence. |

On web, keep the selected bank amount visible beside the allocation list on wide screens. Place **Confirm and post** after the calculation. Keep Overview, Accounting, Reconciliation, Bills and payments, Agreements, Reports, Automation and Migration Center distinct. See the [finance brief](../../../.impeccable/surfaces/web-src-finance-tsx.md).

On web, show current booking alerts and recent recoveries across accounts above the active workspace. Link each notice to its unit. Under Synchronization show approval, channel closures and affected nights before stream details. Separate acknowledgment, evidence verification and recovery history.

On web, start each external booking account with its channel, account ID, mode and setup steps. Link permissions, physical assignment, forwarding, calendar validation and comparison. Show first imports per mapping. Put held evidence beside the matching IDs. Before reassignment, show both units, capacity change, dates and lost permissions together.

On web, place the Airbnb, Booking.com, Vrbo, Expedia or Agoda host guide below Listings and units for confirmed mappings. Keep the mapped property, unit, channel IDs and approval warning above the task. Group outstanding checks ahead of new preparations. Show the method separately for each operation. Keep private guest history in its mapped guide and distinguish prepared, awaiting check and verified outcomes.

For Agoda show the room, plans, booking retrieval, calendar and messaging enrollment independently. Show reply and file eligibility per conversation. Keep the YCS handoff beside each restricted task.

For Expedia show the property, physical allocation, room type and authorized plans. Keep the model, occupancy and currency together in each plan option. Compare local capacity and unassigned or oversold rooms by night. Distinguish an explicit API send, a status lookup and manual verification in Partner Central.

For Vrbo show the rental owner, calendar, inbox and manager checks separately. Label new reservations with a creation reference and show the inbox checkbox for request decisions. Keep pre-approval visible until a reservation is linked. Show the verified damage limit, checkout and filing deadline beside the selected rental.

For Booking.com show the accommodation, room and verified rate plans above the task. Keep pre-booking messaging limits beside the guest thread and show the Extranet check for each missing grant.

Under Synchronization on web, group [Beds24](../../beds24.md) by property and room. Lead with the enabled state and current price. Keep selected operations, limits and the room-wide effect beside the approval. Show last checks, failed scans and outstanding channel checks separately. Place the disable action above history.

In booking tools, lead with property, unit, channel and sync state. On web label the account mode and show each source’s checkpoint and recovery separately. Under Synchronization, place **Reconcile now** beside the latest comparison. Group outstanding dates, missing records and receipt checks by property and unit. Include Direct stays. For Booking email show the account address, permitted sender, last test and last verified notification separately. Keep failed verification and pending reviews visible beside recovery actions. For Calendar feeds show the latest check separately from the last valid import. Put outstanding unit reviews and disputed local dates above the import controls. Keep imported occupancy separate from local holds and provider checks. In the reservation calendar, show the unit’s approval requirement above the channels. Put the closure state, instant-booking warning and manual verification beside each affected listing. Put conflicts, deadlines and missing receipts beside the affected decision. Separate internal evidence, each audience’s approved photos and the outgoing text.

[Preview Jobs](../../../prototype/reve-android/index.html?design=handover&scene=manager) · [Guest handover](../../../prototype/reve-android/index.html?design=handover&scene=handover) · [Job profiles](../../../prototype/reve-android/index.html?design=handover&scene=profiles)

## Resolve a schedule conflict

[Try resolve a schedule conflict](../../../prototype/reve-android/index.html?scene=configure). Follow the [guided interaction rules](../guided-work.md).

## Supplies

Keep storage configuration, assignments, cash review and company expenses in separate Supplies views. Show the location, remaining quantity and deadline with the next action. See [Storage and fulfillment](../../stock.md).

## Property listings on web

Place **Property listings** above the channel account selector. Lead with the property, publication channel and mapped unit. Keep draft revision, unsaved edits, requested change, verified state and existing stay count visible separately. Put field errors and conflict choices beside their values. Show photos in publication order. Place the action review after the saved content and keep outstanding readback ahead of another change.

## Reservation calendar on web

Lead with the physical unit, local night and approval state. Put independent holds above listings. Within a production listing, group fields by verified plan, currency, occupancy and pricing model. Keep the original proposal, observation, prior confirmation and outstanding receipt together. Below the inventory controls show **Manage reservations** per listing, including the mapped host decisions, current quote check and verified history.

## Guest inbox on web

Label production and simulated conversations separately in one list. Put the property, guest, channel and conversation above the reply window. Show the listing and room, linked stay, permitted downloads and current reply method. Keep local refresh separate from a channel read. Show outstanding delivery checks before a new reply. Keep the channel inbox link available for manual review.

## Direct Reve on web

Separate **Direct Reve · production stays** and **Direct Reve · simulated stays** in Property listings. Show the production unit and operator approval beside the draft. Keep native prices and restrictions on the unit calendar. Put the guest's proposed dates and response deadline beside the reservation decision. In Guest inbox label Direct Reve delivery and distinguish queued messages from confirmed receipts.

## Post-stay work on web

Lead reviews and cases with property, unit, channel and mode. Show the verified deadline and permitted action beside each outstanding receipt. When the window closes or the record changes, distinguish verification of an earlier action from permission to act again. Distinguish a received complaint, a host claim and a linked Worker report. Keep internal notes away from response text. Separate provider decisions, final local outcomes and [statement matching](../../booking-accounting.md).

## Language

Keep the interface language separate from the Direct Reve listing language. Show missing and outdated fields beside the saved source.
