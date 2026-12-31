---
name: Reve · Owner
description: Review property activity, explain a charge and decide spending.
---

# Owner master design

[All roles](../README.md) · [Requirements](REQUIREMENTS.md) · [Flows](FLOWS.md)

## Overview

Start with the Owner’s properties. From a property, follow a completed service to its evidence or follow earnings to a statement. A pending request needs its own decision screen with the amount, reason and terms in view.

## Layout

Use [Service Handover](../../../DESIGN.md) in light and dark on Android. Suggest **Properties · Finance · Approvals · Chat** as favorites. Use All and Settings for other destinations. Give Properties and Approvals room to wrap. Reach Inspections and Notifications through All. Open jobs through a property.

The [web workspace](../../../web/src/workspace-routes.tsx) starts at Properties. Use **Spending** for requests and rules. Accounting, Agreements, Bills and payments, Stay earnings, Jobs, Inspections, Chat and Notifications have direct navigation. Open the reservation calendar from a property. Identify production and synthetic units separately.

On the web listing import screen, show the property, channel, account, permission and expiry above the one-time authorization. Keep the private key on this screen and place revocation beside the setup instructions.

## Components

| Screen | Reading order and action |
| --- | --- |
| Properties | Pair a recognizable thumbnail or house fallback with the full name. Keep activity, income receipts, jobs, Stay earnings and notification preferences distinct. Show an explanatory empty state when no property is assigned. |
| Finance | Lead with available balance for each currency. Follow with opening funds, transfers, refunds, income after deductions, expenses, fees and outstanding charges. Separate proposed agreements and outstanding decisions from posted history. |
| Statement entry | Expand the selected entry in place. Group amount, reference, fee, agreement and evidence above the discussion field. Link back to the originating stay when available. |
| Stay earnings | Lead with property, unit, dates and sync state. Show each stage by currency. Keep the bank receipt and amount after management fees distinct. Put permitted photos with the corresponding case decision. |
| Approvals | Separate pending requests from history. Put property, amount and currency, status, category and reason in one decision panel. Follow with quote, applicable rule, notes and history where available. Place a filled **Approve request** and outlined **Decline request** after the decision note. |
| Notifications and Chat | Pair property and time with unread state. Open the related record. Identify the property, job or entry before discussion. Keep device push controls separate from property preferences. |

[Preview Properties](../../../prototype/reve-android/index.html?design=handover&scene=properties) · [Finance](../../../prototype/reve-android/index.html?design=handover&scene=finance) · [Spending request](../../../prototype/reve-android/index.html?design=handover&scene=owner)

## Decide a repair

[Try decide a repair](../../../prototype/reve-android/index.html?scene=decision). Follow the [guided interaction rules](../guided-work.md).

## Supplies

Use the existing spending decision screen for storage issues. Show the property, quantity, item, currency and charge. See [Storage and fulfillment](../../stock.md).

## Booking statements on web

Show Production or Demo beside each stay in the web workspace. Label simulated settlement and keep the Owner’s net share beside the bank receipt.

## Language

Translate approval actions, notification titles and statement controls. Keep property names and conversations as written.
