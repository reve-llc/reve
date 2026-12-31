---
name: Rêve Tropical · Guest
description: Explore properties for sale, contact the agency or follow a private rental trip.
---

# Guest master design

[All roles](../README.md) · [Requirements](REQUIREMENTS.md) · [Flows](FLOWS.md)

## Overview

Guests enter the public Rêve Tropical site through **For sale**. Use **Contact** to reach the agency. The rentals pilot is available by direct link. Let them compare homes by location, capacity and price. Once they request dates, lead with the trip status and what happens next. Keep browser access private and offer recovery for Direct Reve stays. Airbnb guests use Trips. Vrbo, Expedia and Agoda guests sign in to their original channel to check their trips. Booking.com guests use the original channel’s bookings page.

## Colors

The public sales collection, details and contact page use [Dusk](../../../web/src/rentals/dusk.css). Set warm white text (#fffcf2) on charcoal (#191b19). Use amber (#f7d8a0) for card and detail prices, active photos and the main action. Keep the featured price warm white over photography. Shade featured photos behind text and controls. Show selection with an outline as well as color.

For the rental pilot, use the [rentals palette](../../../web/src/rentals.css) with the [web color variables](../../../web/src/style.css). Set deep green text on pale backgrounds, a white search form and a brown search action. Keep the current destination underlined and keyboard focus visible.

## Typography

Use Marcellus for page and listing titles, the detail price and the agency wordmark. Use the bundled Hanken Grotesk for controls, descriptions, contact names, amenities and all other prices. In the rental pilot, reserve the large headline over photography for Stays. Give listing names and the dated total more weight than location or supporting copy.

## Layout

Show **For sale** and **Contact** in the public menu. Keep **Sign in** or **My workspace** in the sales footer. The desktop header includes the office phone number. On Contact, label this link **Call the office** and show the number once in the office section. The featured image fills the width above a three-column collection. Switch to two columns at 900 px and one at 650 px. Stack gallery and details at 900 px.

Only the rental and trip pages include **Stays**, **Long stays**, **My trips** and **Pilot** in their menu. For these rental pages, center desktop content within 77 rem and show three listings per row. Use two columns through 800 px and one through 620 px. Stack detail content on small screens. Preserve readable dates and currency as fields wrap.

Keep the navigation and form fields in place while the page loads. Reserve space for both delivery instructions and button labels on Contact. Show the footer with the page content. If a font arrives too late for the first paint, keep the fallback for that visit.

## Components

| Screen | Reading order and action |
| --- | --- |
| Stays | Follow the island photo with location, dates, guest count and **Find your stay**. Show search feedback next to the form. Lead each result with a photo in a 3:2 aspect ratio, location, property name, capacity and price. |
| For sale | Open with five featured properties, a manual photo strip and **View property**. Keep sort, **Clear** and **Filters** on one compact row. Summarize applied choices beside the result count. Show **Clear** only for active filters. Hide the feature when sorting by price or filtering. Show the full land plan inside the card. Double-click a featured or grid photo to open that image full screen. |
| Sale filters | Open a dialog from **Filters**. Show type and neighborhood, then minimum bedrooms beside the maximum USD price. Hide bedrooms for land and commercial property. Count matches for each choice and on the apply button. **Find by code** opens a separate lookup in the same dialog. |
| Sale detail | Keep the original codes and offer Spanish copy through View original. Pair the photo gallery with the price, dimensions, assigned contact, description and features. Keep a scrollable strip of thumbnails below the gallery. Fit the whole selected photo. A single click opens it full screen without an expand icon over the picture. Put Close at the top right of the viewer. In both views, zoom around the pointer with the wheel and keep the arrows and count below the photo. |
| 3D view | Only sale listings with a model offer **3D view** beside the photo controls. Use the full-screen viewer with Close at top right. Put rotation, zoom and **Reset view** below the model. Keep the same selected photo on return. |
| Contact | Lead with WhatsApp for Andrea Soto, sales agent. Group calls and emails by sales or office services. Place the office inquiry form beside the contacts on desktop and below them on mobile. Follow with local hours, directions, a map of Plaza Colonial with wheel and button zoom, agency history and languages. Link to the collection and social profiles from the footer. |
| Long stays | Use the collection heading, location filter and listing grid. Label monthly prices. Keep the direct request form exclusive to eligible stays. |
| Listing | Preserve Back to results. Pair property image and features with dates, nights and quote. Show Direct Reve or Demo, quote expiry when applicable and the hold terms before name and note. Emphasize **Request dates** and offer **Ask a question** beside it. |
| My trips | Show property, dates and state per trip. On detail show guests, quoted total, decision or hold deadline, then Refresh. Put messages and confirmed attachments before issue history and the issue form. |
| End guest access | Keep the action on the trips list. Explain the loss of browser access and the effect on existing reservations before confirmation. |

See [sales](../../../web/src/rentals/sales.tsx), [contacts](../../../web/src/rentals/agency.tsx), the [rental catalog and details](../../../web/src/rentals/site.tsx), [request form](../../../web/src/rentals/direct.tsx) and [trip screens](../../../web/src/rentals/trips.tsx).

## Request a stay by example

[Try request a stay by example](../../../prototype/reve-android/index.html?scene=stay). Follow the [guided interaction rules](../guided-work.md).

## Published Direct stays

Use the selected cover image, public name, location, guest capacity and base currency on each card. Show the remaining approved photos and guest policies in detail. Keep **My trips** available when the listing leaves Stays. Use the title recorded at first contact for existing trips.

In **My trips**, place **Original nightly quote** and **Trip history** above the conversation. Keep the current dates and status visible when these sections are closed. Show the rate and fee for each original night in the quoted currency.

On Direct Reve trips, show saved policies, original price and current state above the conversation. Keep **Change dates**, **Cancel stay** and **Save a recovery code** separate. Put the replacement offer, expiry and decision beside the affected dates. Show **Recover a trip** on the list even when empty. Hide the code after closing the panel.

## After checkout on web

On a completed Direct trip place **Review your stay** above the conversation. Explain the private audience. After saving, show the rating, text and confirmed property response in the same place.

## Language

Keep the globe and current language together in a compact header button. Open a dialog with native language names in three columns on desktop and two on phones. Mark the selected choice with a check and give **Follow system language** its own row. Keep the gallery and filters in place. Offer View original beside translated listing copy.
