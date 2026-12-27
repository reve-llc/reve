# Calendar feeds

Use **Booking accounts** with synthetic listings or an [approved production source](booking-pilot.md#production-source-rehearsal). Add the Calendar method and confirm a listing and its unit. Import and export are independent. Neither needs a paid channel manager. No source is configured by default.

## Import

1. Give the operator the mapping UUID shown under **Calendar feeds**. Provide an authorized test feed privately. Never put a private URL in an issue, a listing, a screenshot or an access log.
2. The operator sets `REVE_CALENDAR_SOURCES` on the service and any separate scheduler using a secret store. Its value is a JSON object mapping each authorized mapping UUID to one private HTTPS calendar URL. A synthetic example is `{"10000000-0000-4000-8000-000000000009":"https://example.test/unit.ics"}`. Use the actual mapping UUID. The app rejects non-HTTPS sources, nonstandard ports, redirects and private network destinations.
3. The Admin enables imports for that mapping. Changing the configured URL requires fresh authorization. Pause to stop refreshes without losing blocks. A scheduled sweep checks due calendars every 15 minutes, in batches of up to three per sweep. The app shows the last check, last valid import, next check and open unit reviews. An approved replacement awaits its own check. Verify uncertain nights directly with the channel.
4. Supply one [iCalendar 2.0](https://www.rfc-editor.org/rfc/rfc5545.html) document up to 1 MiB and 1,000 components. Use individual all-day VEVENTs with stable UIDs and property-local DATE values for DTSTART and exclusive DTEND. May 3 through May 6 occupies May 3, 4 and 5. Expand recurring or timed events into individual all-day ranges at the source before import. See [Airbnb calendar sync](https://www.airbnb.com/help/article/99) and [Vrbo calendar sync](https://help.vrbo.com/articles/How-do-I-import-my-iCal-or-Google-calendar) for the providers' subscription workflows.
5. Increment SEQUENCE on changes, or use a newer UTC LAST-MODIFIED. Reve treats conflicting changes with no newer revision as disputed. Use STATUS:CANCELLED with the same UID, matching dates or no dates, and a strictly newer revision to release that event’s own blocks. A missing event alone cannot prove cancellation. Check the source if dates remain blocked. The feed may include an explicit X-REVE-RESERVATION-ID matching a verified channel reservation reference. Dates or guest names alone never link records. A calendar cancellation cannot cancel a confirmed reservation.

## Check feed integrity

A poll is due 15 minutes after the previous attempt. One extra interval allows for a delayed scheduler sweep. More than 30 minutes between checks means a missed check, including when the next response is valid. Before the first poll, a delay of more than 15 minutes past its due time counts as missed. A failed request or a changed authorization warns immediately. A gap of more than 30 minutes since the last valid import also makes the data stale.

| Feed | What to check |
| --- | --- |
| Current | A complete response agrees with the known events. Unchanged data refreshes the last valid time without repeating changes. Check any outstanding unit review separately. |
| Incomplete | Check for malformed data, a truncated file, an empty response or a missing event. Newly supported dates close immediately. Missing events and cancellations from a partial document cannot release nights. |
| Stale | Check the scheduler, method access and authorized source. Other due mappings continue to poll. |
| Inconsistent | Verify older revisions, conflicting dates or cancellation evidence. Compare both ranges with the provider. Disputed dates remain separate blocks. |

Compare only nights in both coverage windows, starting on the current date in the property's time zone. By default a subscription covers today and all future dates. A bounded adapter may supply both `X-REVE-COVERAGE-START` and `X-REVE-COVERAGE-END` as calendar-level YYYYMMDD dates with an exclusive end. An old event ending at the start of the new window is outside the comparison. A valid empty calendar with no outstanding events in range is allowed. An empty HTTP body is invalid.

Reve records checks and normalized snapshots by mapping with a digest of each UID. It stores no private URL, guest summary or original document in that history. On a partial read, complete events can add protection without replacing the last valid snapshot. A repeated finding updates the open review for that mapping, UID and date range. A successful retry, pause or renewed authorization never clears the review. Verify occupancy directly with the channel and retain the restrictions pending reconciliation. In **Synchronization**, [verify the current snapshot and reconcile each account](booking-pilot.md#investigate-and-recover-a-synchronization-incident). A calendar review cannot prove a closure reached another channel.

## Export

Choose **Create private link** and copy it directly to the authorized calendar subscriber. The subscriber fetches current availability on its own schedule. The response contains only dates, opaque UIDs, revisions, cancellation markers and a generic summary. The feed excludes the originating listing's own observations. Reve ignores its own calendar UIDs on reimport.

Treat the link as a secret. Restrict or redact platform and proxy request logs for calendar paths. Replace the link to rotate access, or disable export to stop sharing. Revoking the Calendar method invalidates all its links and stops future imports. Reassignment never transfers an old mapping's permissions to its replacement.

## API

Send the current Admin profile in `X-Reve-Profile` for the following requests.

- `GET /api/v1/booking/accounts/{id}/calendars` returns confirmed mappings, status, local occupied ranges and overlap flags. Source URLs and active export secrets are omitted.
- `POST /api/v1/booking/accounts/{id}/calendars` takes `{"mapping":"…","action":"enable"}`. Use `enable` or `pause` for imports and `rotate` or `disable` for exports. Only `rotate` returns the private `exportPath`. Resolve it against the workspace origin.

A subscriber can GET the private path without a workspace session. The service checks the issuing Admin's current property access, method and active mapping on each read. Responses are non-cacheable. Revocation cannot recall copies already downloaded.
