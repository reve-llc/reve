# Calendar feeds

Use **Booking accounts** with synthetic listings or an [approved production source](booking-pilot.md#production-source-rehearsal). Add the Calendar method and confirm a listing and its unit. Import and export are independent. Neither needs a paid channel manager. No source is configured by default.

## Import

1. Give the operator the mapping UUID shown under **Calendar feeds**. Provide an authorized test feed privately. Never put a private URL in an issue, a listing, a screenshot or an access log.
2. The operator sets `REVE_CALENDAR_SOURCES` on the service and any separate scheduler using a secret store. Its value is a JSON object mapping each authorized mapping UUID to one private HTTPS calendar URL. A synthetic example is `{"10000000-0000-4000-8000-000000000009":"https://example.test/unit.ics"}`. Use the actual mapping UUID. The app rejects non-HTTPS sources, nonstandard ports, redirects and private network destinations.
3. The Admin enables imports for that mapping. Changing the configured URL requires fresh authorization. Pause to stop refreshes without losing blocks. A scheduled sweep checks due calendars every 15 minutes, in batches of up to three per sweep. The app shows the last successful import, next check, failures and overlapping nights. Treat a failed or stale calendar as incomplete. Verify uncertain nights directly with the channel.
4. Supply one [iCalendar 2.0](https://www.rfc-editor.org/rfc/rfc5545.html) document up to 1 MiB and 1,000 components. Use individual all-day VEVENTs with stable UIDs and property-local DATE values for DTSTART and exclusive DTEND. May 3 through May 6 occupies May 3, 4 and 5. Expand recurring or timed events into individual all-day ranges at the source before import. See [Airbnb calendar sync](https://www.airbnb.com/help/article/99) and [Vrbo calendar sync](https://help.vrbo.com/articles/How-do-I-import-my-iCal-or-Google-calendar) for the providers' subscription workflows.
5. Increment SEQUENCE on changes, or use a newer UTC LAST-MODIFIED. Unversioned changes follow retrieval order. Mark an event STATUS:CANCELLED to release its block. A missing event alone cannot prove cancellation. Check the source if dates remain blocked. The feed may include an explicit X-REVE-RESERVATION-ID matching a verified channel reservation reference. Dates or guest names alone never link records. A calendar cancellation cannot cancel a confirmed reservation.

## Export

Choose **Create private link** and copy it directly to the authorized calendar subscriber. The subscriber fetches current availability on its own schedule. The response contains only dates, opaque UIDs, revisions, cancellation markers and a generic summary. The feed excludes the originating listing's own observations. Reve ignores its own calendar UIDs on reimport.

Treat the link as a secret. Restrict or redact platform and proxy request logs for calendar paths. Replace the link to rotate access, or disable export to stop sharing. Revoking the Calendar method invalidates all its links and stops future imports. Reassignment never transfers an old mapping's permissions to its replacement.

## API

Send the current Admin profile in `X-Reve-Profile` for the following requests.

- `GET /api/v1/booking/accounts/{id}/calendars` returns confirmed mappings, status, local occupied ranges and overlap flags. Source URLs and active export secrets are omitted.
- `POST /api/v1/booking/accounts/{id}/calendars` takes `{"mapping":"…","action":"enable"}`. Use `enable` or `pause` for imports and `rotate` or `disable` for exports. Only `rotate` returns the private `exportPath`. Resolve it against the workspace origin.

A subscriber can GET the private path without a workspace session. The service checks the issuing Admin's current property access, method and active mapping on each read. Responses are non-cacheable. Revocation cannot recall copies already downloaded.
