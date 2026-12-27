# Private Direct Reve trips

A guest stays outside workspace profiles. **My trips** uses a private browser session. A workspace login, guest name, booking reference or trip URL alone cannot open a trip. Anyone using an unlocked browser can see its trips. Use a private browser for stays.

## Prepare for recovery

1. Open **My trips** and choose a Direct Reve trip. Expand **Save a recovery code** and select **Create recovery code**. Confirm replacement of any previous code.
2. Store all 43 characters in a private password manager. The code can transfer that trip and its private conversation. Never include it in a support message or a URL. Use **Hide code** when finished.
3. To invalidate a saved code, use **Revoke code** on that trip. To replace a lost code while the original browser still has access, create another one.
4. On a shared device, use **End guest access** in My trips before leaving. This signs the browser out of all trips. Reservations and unused recovery codes remain valid. Demo trips are browser-only and cannot be recovered.

## Move a trip

On the new browser, go to **My trips → Recover a trip**. Enter the code and select **Move trip here**. The server verifies possession, transfers this trip, and consumes the code together. Other trips stay on their original browser. The old browser loses access to this trip, including messages and private downloads. Generate another code on the new device for future recovery.

If the response is interrupted, reload **My trips** before retrying. Codes expire at the earlier of 90 days from creation and the conversation retention deadline. An old, used, revoked or expired code cannot restore access. Without a working code or the original session, there is no self-service recovery. Contact the property through a previously verified channel for help with the reservation. Never rely on a name alone to establish identity.

## Change a confirmed stay

Before arrival day, select **Change dates** and **Check new dates**. Review the rate and fee for each night. The new total and currency must match the agreed booking. Ask the property about a different price, an in-stay change or a refund.

Select **Request date change**. The property must accept before the 15-minute offer expires. The original stay remains in effect until a successful decision. A quote reserves no replacement nights. The server rechecks the exact offer, local dates, party, occupied nights, current assignment, policy and stay revision under lock. A rejected or expired request leaves the old stay unchanged.

For cancellation, select **Cancel stay → Request cancellation** and confirm. Where permitted the property can accept immediately. Otherwise, check **Refresh** for the decision. Only one guest change can be waiting on the current stay revision. The original nightly breakdown and trip history remain available after unlisting. No cancellation sends a payment or calculates a refund.

## Verification

Use a disposable PostgreSQL database in `REVE_TEST_DATABASE_URL` and run `go test -count=1 -run '^TestDirect(Recovery|GuestChanges)' ./server`. The recovery suite exercises a single-use transfer after sign-out, simultaneous claimants, replacement, revocation, expiry and unrelated trips. The change suite verifies holds and maintenance, wrong-browser denial, price changes despite an unchanged total, repeated decisions and no financial postings. See [the pilot runbook](booking-pilot.md) for browser coverage.
