# Owner browser

## One-time production listing import

Use this option only when the provider expressly permits automated reading of
an exported listing report for this account. It covers listing and unit IDs
for a single property. Keep any login and provider data on the Owner’s device.
For other accounts, open the host dashboard manually and enter the IDs in
**Booking accounts → Listings and units**. Email and calendar imports can run
without any browser permission.

1. Apply migration 056. The operator verifies written permission for this
   operation and adds `listingExport` to the corresponding account record in
   `REVE_BOOKING_SOURCES`. Replace these sample values. The permission reference
   is visible to the connecting Admin and designated Owner.
2. Keep an approved free calendar or email method connected. All assignments,
   including pending ones, must belong to the same property. Resolve conflicting
   assignments first. The Owner and Admin must both have access.
3. In **Booking accounts → Owner listing import** share the setup link with
   the designated Owner. The Owner checks the property, channel, account,
   evidence and expiry before selecting **Authorize one listing import**.
4. Use Node 22 or newer and Chrome. Run `npm --prefix scripts/owner-browser ci`
   from the repository root. Run the command shown on the Owner screen with
   the absolute path to the approved report. Paste the key only at the hidden
   prompt. It expires in five minutes or when permission ends, whichever comes
   first. Either person can choose **Revoke listing import**. Authorize again
   if the report was unreadable, the connection changed or the import expired.
5. The Admin selects **Refresh setup** to review new listings. Duplicates do
   not change existing mappings. Confirm a physical allocation before relying
   on occupancy. The import grants no right to read reservations or send replies.

The following example shows the operator field.

```json
{
  "listingExport": {
    "propertyId": "10000000-0000-4000-8000-000000000001",
    "ownerId": "00000000-0000-4000-8000-000000000002",
    "evidence": "Sample permission reference",
    "expires": "2027-04-01T00:00:00Z",
    "operation": "listing.read"
  }
}
```

The tool expects a normalized HTML report prepared from an authorized export.
This is Reve’s input format. Confirm the original provider IDs before conversion.
Use one main element, 1–100 listing rows and a local file up to 1 MiB.

```html
<main data-property="10000000-0000-4000-8000-000000000001"
      data-channel="airbnb" data-account="Test Casa">
  <div data-listing="listing" data-unit="room"></div>
</main>
```

After checking consent with Reve, Playwright opens an isolated offline Chrome
page. It reads IDs from an inert template and sends only those IDs and the
account and property scope to Reve. No live site, report text, browser profile
or provider credentials are needed. Use `npm --prefix scripts/owner-browser test`
and `TestOwnerListingExport` for the offline reader and permission checks.

The designated Owner uses `GET /api/v1/booking/accounts/{id}/listing-export`
to review scope and posts `authorize` with the displayed grant and revision.
Either authorized profile can post `revoke`. The one-time key only permits
`begin` and then `import` at `POST /api/v1/booking/listing-export/{id}`.
Both calls recheck the property, permission, current free source and account
revision. The browser tool sends `account`, `propertyId` and `rows` with
`listingId` and `externalUnitId`. After a successful import the server clears
the key hash and records the count of newly pending listings.

## Synthetic browser pilot

This pilot uses a dedicated Chrome window and a synthetic account. It supports
automatic reservation reads and optional replies to one sample guest thread.
Every page is served in memory at `https://booking.invalid`. The browser cannot
select a destination from server data. There is no adapter for a live website.
Use sample accounts, properties and messages only. Never enter provider
credentials. No existing profile or cookies are needed.

## Set up a test connection

1. Use a test database with migration `030_booking_browser.sql` applied. Start
   the API and run the usual scheduler for incoming event acknowledgments.
2. In **Properties → Booking accounts**, connect a simulated account, for
   example Vrbo with sample account ID `pilot-casa`. Confirm a mapping with
   listing ID `listing` and external unit ID `room`. Give the designated
   Owner access to every property on the connection. All its listings need
   confirmed mappings. The fixture supplies a stay on May 3–6, 2027.
3. The operator must register the permission record for this simulation on
   the API server and scheduler. Use the connection UUID from **Owner setup**
   and the designated Owner's profile UUID. Replace the example values below
   in `REVE_BROWSER_PERMISSIONS` and restart those processes.

```json
{
  "00000000-0000-4000-8000-000000000001": {
    "account": { "channel": "vrbo", "externalId": "pilot-casa" },
    "owner": "00000000-0000-4000-8000-000000000002",
    "evidence": "Synthetic permission record 123",
    "expires": "2027-12-01T00:00:00Z",
    "actions": ["reservation.read", "message.send", "operation.status"]
  }
}
```

Leave this setting unset to disable all browser access, including Airbnb.
For read-only permission, list only `reservation.read`. Reply authorization
requires both `message.send` and `operation.status`. A test permission record
never establishes real provider permission. Any future live integration needs
documented permission covering that provider, account, method and each action.

## Pair on the Owner's device

The Admin can share the **Owner setup** address with the designated Owner.
After signing into Reve, the Owner reviews the account and permission record,
optionally allows replies, then selects **Authorize reservation reads and pair**.
Copy the private pairing key immediately. Refreshing the page clears it.

Use Node 22 or newer and Chrome. Set `CHROME_PATH` if the executable is
outside `/usr/bin/google-chrome`. Run from the repository root, substituting
the trusted Reve HTTPS origin or local loopback API and the connection UUID.

```sh
npm --prefix scripts/owner-browser ci
npm --prefix scripts/owner-browser start -- http://127.0.0.1:8080 00000000-0000-4000-8000-000000000001
```

Verify the displayed server, then paste the key at the hidden terminal prompt.
Only Reve receives the key and stores its hash. Select **Open synthetic account**
within two minutes. Leave Chrome and the terminal running for automatic checks
every 15 seconds. Refresh the browser status in Reve to see the last successful
action. The Admin can queue a sample reply when authorized.

## Recovery

- After two minutes without contact, Reve shows the browser as offline. Restart
  the local process or pair again. Check the server address and mappings.
- An expired session, unexpected page or access challenge stops the browser.
  The Owner must resolve access manually and pair again. An unexpected page
  requires operator review first. A change to the registered permission also
  requires fresh consent. Existing reservation checkpoints survive pairing.
- The Admin or Owner can revoke browser access. Disconnecting the account,
  revoking or replacing the pairing invalidates its key. Unsent replies are
  held permanently. An already dispatched reply may still have taken effect.
- Reve records a reply as awaiting confirmation before dispatch. Chrome reads
  the sent thread independently and compares the operation ID, account,
  thread and text. A missing receipt leaves the reply unresolved. After five
  attempts including the initial dispatch, spaced at least 30 seconds apart,
  Reve asks for review. **Check delivery again** only rechecks status. Never
  resend an uncertain reply. Synthetic receipts live in memory and a process
  restart can leave a reply permanently unverifiable.

Run `npm --prefix scripts/owner-browser test` for headless Chrome checks.
With `REVE_TEST_DATABASE_URL` pointing at an isolated PostgreSQL database, run
`go test -race -count=1 -run TestOwnerBrowser ./server` to check pairing,
isolation, revocation, reconciliation and durable imports.
