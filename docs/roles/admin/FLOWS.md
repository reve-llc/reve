# Admin flows

[Master design](DESIGN.md) · [Requirements](REQUIREMENTS.md) · [All roles](../README.md)

## Invite a teammate or Owner

1. Open **All → Invitations** on Android or **Invitations** on web. Choose one property, the role and the person’s name.
2. Show the one-time QR code, share link and expiry together. Choose email separately. Confirm before replacing or revoking device access.
3. The recipient opens **Accept an invitation** and scans or pastes the link. Keep paste available after camera denial. Replace an expired invitation before trying again.

## Schedule a visit

1. In **Jobs → Schedule job**, choose a property. Select a task with instructions or a workflow with ordered evidence. Set the time, access window, worker and prerequisites.
2. For recurring work, open **All → Job profiles**. Set a guest offset or calendar rule, access duration and assignment. Under **Properties → Automatic jobs and stays**, check the local time zone, guest dates, worker by service and any profile or workflow override.
3. Check **Needs attention**. Assign an eligible Worker to unassigned work. Open the job, then go Back and check the filters. Clear filters if no rows match.
4. In **All → Inspections**, choose the job and Inspector, enter standards and known issues, then **Assign required inspection** where needed. The [Inspector](../inspector/FLOWS.md) receives the check.

## Choose a walkthrough reference

1. Give each photo or video its own step. Specify a landmark and framing cue. For video, name the start, direction and end. For example, “Stand in the terrace doorway. Start on the sofa and pan slowly right to the sea.”
2. Open a completed job’s checklist and check the final attempt for private details. Choose **Set as reference**, confirm each standing position, then **Use this walkthrough**.
3. Assign the same route to a [different Worker](../worker/FLOWS.md#complete-a-walkthrough). Verify that a new completion leaves the guide intact. To change it, open another completed visit and choose **Replace reference → Confirm replacement**.

## Check arrival readiness

Open **Staffed check-in → View guest handover**. Read the arrival time and follow the block to checkout, cleaning or a required inspection. A returned check goes through [correction](../worker/FLOWS.md#correct-returned-work) and another inspection. Refresh after confirmation. A pass clears only the inspection condition. Check the other prerequisites before announcing readiness. After a cancellation, review any reservation jobs still required by a manually scheduled visit.

## Handle a claim

Open the job’s **Supplies and claims**. Check quantities and storage or inspect the repair evidence. Arrange a follow-up job where needed. Create a spending request with the reason and quote for [Owner review](../owner/FLOWS.md#decide-a-request). When eligible, authorize a Worker purchase within a stated limit. Review the receipt, delivery and reimbursement separately.

For a claim marked **Handled in Supplies**, continue in **Supplies**. If a technician flags a repair, resume the job or request rework so the technician can finish the checklist and confirm the repair. Refresh and review any newer report before deciding.

## Connect a booking source

On web, open **Properties → Booking accounts**. Choose **Synthetic** for rehearsal or **Production** for an [approved source](../../booking-pilot.md#production-source-rehearsal). Confirm a matching unit and configure each method. Check **Synchronization** and each feed before relying on dates. Verify production availability directly on the channel. Revoke a single method to stop it independently.

1. Review **Connection methods** for the selected account. Choose **Check verified Calendar IDs** or **Check verified Email IDs** after an operator correction. Use **Check IDs in the host dashboard** for manual setup.
2. For an authorized offline report on a production account, open **Owner listing import**. Give the setup link only to the designated Owner. After the [Owner import](../../owner-browser.md), choose **Refresh setup**.
3. In **Listings and units**, review discovered IDs. Compare the exact account, listing and physical unit on the channel. Choose the same Reve unit across listings for the same home. For pooled rooms, obtain a single verified allocation first. Resolve any permission gaps before **Replay held evidence**.
4. Verify any open calendar incidents under Synchronization first. To change a confirmed mapping choose **Reassign unit → Preview reassignment**. Check the destination, affected dates and access changes. Choose **Confirm reassignment**, then verify the new calendar, permissions and protected nights. Prior stays and messages keep their original assignment.
5. Select **Refresh setup** after the [first imports](../../booking-pilot.md#verify-the-first-import). Compare the first observed coverage with current status. Resolve open discrepancies before accepting stays.

Under **Booking email**, check the permitted sender and choose **Create forwarding address**. Complete [forwarding and a safe test](../../booking-pilot.md#test-the-forwarding-route) with the operator. Select **Refresh notifications**. Check the latest verified sender and any review separately. After correcting a mapping, choose **Retry import**. If you replace the address, update the forwarding rule and repeat the test.

Under **Calendar feeds**, compare **Last check** with **Last valid import**. If **Unit needs review** appears, check the affected dates and current revision with the channel. Keep disputed nights closed through reconciliation, even after a [current response](../../calendar-sync.md#check-feed-integrity).

Open a **Booking alert** to [investigate a synchronization incident](../../booking-pilot.md#investigate-and-recover-a-synchronization-incident). Acknowledge it, verify disputed nights and check each closure. For an iCal issue retry the feed and verify the fresh snapshot with a channel reference. Review **Recovery history** after reconciliation.

After an outage, [recover the missing changes](../../booking-pilot.md#reconcile-reservations-after-an-outage) and choose **Synchronization → Reconcile now**. Check the comparison time, property and unit. Verify each missing record, disagreement and receipt with its source. Retry interrupted comparisons. Keep disputed dates closed until the evidence agrees.

## Check an Airbnb host action

1. Open **Properties → Booking accounts → Airbnb host guide**. Choose the mapped listing. Check each method under **Permissions for this listing**.
2. For an anonymous calendar block, compare the UID with the original host record and verified confirmation code. [Link the matching records](../../channel-adapters.md#airbnb-host-guide) and reconcile. Leave uncertain dates protected.
3. For a claim choose **Resolution Center claim → Guest cases**. Confirm the stay, eligibility, currency, amount and deadline. Link evidence. Choose **Prepare manual action**. Enter the case reference, receipt, listing and unit IDs only after verifying the result. Check an uncertain submission in the Resolution Center before taking another action.
4. Review **Guest history** using the original thread. Use **Guest self-service** to give the guest only the Trips link. Keep workspace records and internal evidence private.

## Check a Booking.com room

1. In **Booking accounts → Booking.com host guide** choose the mapped room. Compare the accommodation and room IDs, quantity and plans with the Extranet. Keep verified email and each eligible calendar active.
2. Check **Confirmed reservation** for the delivery method. Match the reservation number and room reservation ID before changing one room. Check all outstanding OTA receipts under **Synchronization**. Never release another room when amending a stay.
3. For inventory, verify the resulting quantity by night. For rates, compare the room plan, occupancy and currency. Save the preparation and start a manual check. Verify the outcome in the Extranet before recording a receipt. Keep disputed nights protected through reconciliation.
4. For a held pre-booking response, check the Extranet inbox before expiry. Share only the [guest bookings link](../guest/FLOWS.md#review-a-bookingcom-reservation). Check commission statements and payout eligibility separately.

## Check a Vrbo rental

1. In **Booking accounts → Vrbo host guide**, select the rental. Compare the owner, listing and rental unit. Verify the calendar, inbox and manager independently. Check the inbox request before accepting or declining it. For a new reservation choose **create** and enter the **Creation reference**.
2. Open **Inquiries and pre-approvals**. Check the traveler thread. Wait for a verified reservation before scheduling work. If a reply receipt is missing, check delivery in the original inbox and confirm the listing and thread IDs. Share the [guest link](../guest/FLOWS.md#review-a-vrbo-trip) only.
3. For a **Damage deposit claim**, choose the reservation and check the limit, currency, checkout and exact deadline. Record inspection evidence. Follow the [filing checks](../../vrbo-expedia-agoda.md#human-actions) before recording an outcome.

## Check an Expedia room

1. Under **Booking accounts → Expedia host guide**, compare property, room type and allocation with Partner Central. Select **Nightly availability** and the first date. Check the [14-night comparison](../../vrbo-expedia-agoda.md#expedia-host-guide) and investigate oversold or unassigned rooms.
2. For a rate or stay restriction, select the exact plan, currency, occupancy and pricing model together. For a reply, verify the traveler and original room stay. Save the preparation and review each permission. Use an authorized API action or start a manual check.
3. If a receipt is missing, choose **Check API receipt** or verify the original result in Partner Central. Confirm the allocation and any traveler thread. Keep disputed nights protected until all accounts reconcile. Share only the [guest trips link](../guest/FLOWS.md#review-an-expedia-trip).

## Check an Agoda room

1. In **Booking accounts → Agoda host guide**, check the [room and plan](../../vrbo-expedia-agoda.md#agoda-host-guide) against Agoda YCS. Compare 14 nights under **Nightly availability**. Verify closures separately in the property calendar.
2. Open **Guest history**. Check the original booking ID, conversation and reply rights. Include text with permitted files. Omit restricted attachments. If messaging is unavailable, continue in YCS and keep booking retrieval active. Share only the [guest link](../guest/FLOWS.md#review-an-agoda-booking).
3. Review the preparation. Use an approved API action or **Start manual check**. Check any outstanding receipt or verify the exact room and thread in YCS before recording the outcome. Leave disputed nights closed through reconciliation.

## Decide a stay

1. On web, open **Properties → Booking accounts**, confirm the listing and physical unit, then check [routing](../../booking-routing.md), inventory and [service rules](../../reservation-jobs.md). Enable **Direct stays** for a [demo request](../guest/FLOWS.md#request-dates).
2. Open the [reservation calendar](../../reservations.md). Check conflicts, dates, price and expiry. Review the proposal and confirm acceptance or propose and confirm a decline. Discarding the proposal leaves the request open. A changed price requires a fresh quote. When approval is required, check [channel closures](../../booking-inventory.md#unit-protection-and-channel-closures). Close and verify disputed nights directly on the channel before reconciling each account.
3. Check the confirmed reservation and service decisions. A direct hold expires or releases on decline. Check sync alerts and verify uncertain receipts before repeating an operation.

## Resolve a guest issue

1. On web, open [Guest inbox](../../guest-inbox.md), check the conversation and any [scheduled reply](../../guest-automation.md). In [Guest cases](../../guest-cases.md), distinguish a received complaint from a new claim. Link the stay and evidence, choose the remedy and review disclosures. Schedule repair and spending separately.
2. Verify action rights and deadlines before each manual channel step. If the deadline passes or a stay or review changes after you acted, record the original verified receipt without repeating the action. Discard only after confirming nothing was sent. Record the provider decision separately. Record the final local outcome separately. Match any simulated settlement in [Booking accounting](../../booking-accounting.md).
3. In [Guest reviews](../../guest-reviews.md), check the assignment, current revision and response deadline. Preview the response before proposing it. Check the channel before posting manually and record the matching receipt. For a [Direct Reve review](../guest/FLOWS.md#review-a-completed-direct-stay), confirm the reply in Reve. Resolve internal work separately.

## Review a property account

Open the property’s activity and record received income against the correct currency. Propose agreement terms and wait for [Owner confirmation](../owner/FLOWS.md#check-a-charge). On web, use **Migration Center** for private source documents. In **Accounting**, check the bank amount against property allocations and fees before posting. Use a linked reversal and replacement for a correction. Review outstanding bills, payment authority and automation separately. For period close, reconcile the sources, check balances by currency and export the journal from Reports. After a handover, check the previous Admin’s posted movements and confirm that both queues are clear.

## Reconcile a deposit

In [Booking accounting](../../booking-accounting.md) on web, review earned components and confirm the simulated payout. In **Reconciliation**, record the receipt. Match it to the payout and review allocations, fees and any outstanding amount. Open **Stay earnings → Statement entry** to check the property share. Use [Accounting](../../accounting.md) for posting and corrections. A partial receipt leaves the balance open.

## Resolve a schedule conflict

Open Configure schedule. Ask to start immediately. Compare the original, create a Casa Maré exception and inspect history. Replace the system schedule, open the outdated request, then restore it once or permanently.

## Supplies

Open All → Supplies → Setup. Configure the group, items and staff, then enable the counted property. Review Available work and Assigned work. Use Property targets to schedule an urgent shortage or record an exception. See [Storage and fulfillment](../../stock.md).

## Manage property listings on web

1. In **Properties → Booking accounts → Property listings**, choose the property and **Shared property draft**. Open **Preview property details**. Check the public name, location and photos. **Fill empty fields** leaves existing entries alone. Add licensed photos, choose the cover and **Save draft**. Incomplete drafts stay private.
2. Choose **Direct Reve** or a channel account and mapped unit. Compare **Preview shared draft** with the channel version. Check the capacity, currency, nightly price, plan where applicable and guest policies. Save the channel draft separately. For changed imports choose **Keep my draft** or **Use channel value** for each conflicting field. After a stale save, **Refresh listing** and compare the latest saved draft with unsent edits.
3. For a new external listing choose **Create for** the physical unit. Check the account for an existing listing before starting. Complete the authorized checklist once. If a response is missing, look up the original action in the host dashboard. Record the exact IDs, title and status reference. Only a confirmed absence permits another attempt. Open the resulting mapping to publish.
4. Review the action and permissions. **Confirm publish** makes the selected Direct listing visible in [Stays](../guest/FLOWS.md#find-a-home). On an external channel, **Start manual action** leaves the requested change pending. Check the exact listing, room, dates and affected fields with the provider. Record the readback only after independent confirmation. Leave an uncertain action open.
5. Use **Apply edits**, **Pause sales**, **Resume sales** or **Unlist** on the selected channel. Check future stays and the verified state after each change. Keep the connection active for the reservation calendar, guest history, claims and accounting. See the [listing rehearsal](../../booking-pilot.md#property-listing-rehearsal).

## Change a production night or stay

1. Select a production unit and date under **Reservation calendar**. Apply or end local maintenance and temporary holds independently. Check [closure warnings](../../booking-inventory.md#unit-protection-and-channel-closures) for each listing.
2. Open the [verified plan](../../booking-inventory.md#production-nightly-changes). Compare the observed and confirmed amounts. Change one field, check the resulting value on the channel and record its receipt. After an uncertain send use the original lookup.
3. Expand **Manage reservations**. Follow the [provider stay steps](../../reservations.md#manage-provider-stays) to decide a request, start a booking or amend, cancel, check in or complete a stay. Verify the exact room and refresh the calendar. Check service decisions and [accounting adjustments](../../booking-accounting.md) separately.

## Reply to a guest on web

1. Open **Guest inbox** or **Guest history → Open conversation in Guest inbox** in the host guide. Match property, channel, room, guest and thread. A [question](../guest/FLOWS.md#contact-the-property) holds no dates.
2. Choose **Check channel for messages** where authorized. Finish all available pages. Read the reply window, file restrictions and [delivery mode](../../guest-inbox.md#reply-to-an-external-guest). Use a private draft when a method is unavailable.
3. For a manual check, verify the original conversation in the channel inbox and record the provider reference. For an uncertain API reply use **Check receipt**. Keep that result open until verified. Reopen the same thread for follow-up after checkout or unlisting.

## Manage native Direct stays

1. Follow [native sales setup](../../direct-bookings.md#configure-native-direct-sales). Check the production unit and active channel mappings. Review **Change Direct Reve prices and restrictions** on the selected night. Use the same currency as the published price.
2. In **Reservation decisions**, compare the request against the existing stay and any alerts. Confirm an eligible decision or discard the change. A guest move must preserve the total and currency. Check cancellation terms and settle any approved adjustment separately. If the unit is disputed, verify all external closures and reconcile each account before resuming automatic acceptance.
3. In **Guest inbox** open the Direct Reve thread. Choose **Propose reply**, then **Confirm reply** for manual delivery. Check the receipt after the scheduler runs. Use the same thread after unlisting. Review issues under **Guest cases**. Never request the guest's [private recovery code](../../direct-access.md).

## Optional paid checks on web

1. In **Booking accounts**, choose a production account and open **Beds24** for the confirmed unit. Review the account, property, room, offer, rate plan, price and scope.
2. Select booking checks and any additional routes. Review the linked channels before choosing a room blackout. Accept the offer and enable the connector.
3. Use **Refresh Beds24** to inspect quota delays, both scans, unresolved notices and the most recent approval decisions. Check each channel separately after a blackout.
4. Disable paid access when needed. Continue free imports, [check stopped notifications](../../booking-routing.md#optional-production-routes) and reconcile the unit before restoring automatic acceptance. Manage the subscription directly in Beds24.

## Language

Open **Property listings** on web and select a Direct Reve draft. Choose a listing language, enter the translated title, description, amenities and policies, then save. After a source change, correct the text or mark it reviewed. Use the usual approval and publication steps. Check the guest page in that language.
