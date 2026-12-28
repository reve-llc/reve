# Schedule work from reservations

Use a synthetic account for testing. A production assignment can schedule actual work. Review staffing and use Observation before enabling automatic changes. In **Booking accounts**, confirm the listing's unit, open **Reservation jobs** and choose a property. Open **Job rules** to set up the team. Each booking account and property has its own rules.

1. In **Automatic jobs and stays**, set the property's local time zone. The zone defaults to the selected job profile, then UTC.
2. Invite Workers and an Inspector to the property. Publish one checklist each for `guest_checkin`, `guest_checkout` and `cleaning`. Housekeeping can use a `housekeeping` or `cleaning` checklist.
3. Choose each Worker's start time and access window. Select staffed or self check-in, concierge or lockbox key return, and inspection standards. The Worker on the inspection job handles corrections. The Inspector uses **Inspections** to record the result and photos.
4. Choose the interval for housekeeping. Zero disables it. A three-night stay with a daily interval gets two visits between arrival and departure, in addition to the four turnover jobs.
5. Save rules. This evaluates current stays immediately. The regular scheduler checks new reservation events every minute. Use **Refresh decisions** to see the latest changes and exceptions.

| Mode | What happens |
| --- | --- |
| Manual (default) | The Admin schedules work directly. Switching back to manual pauses automatic changes and leaves existing work intact. |
| Observation | Record proposed changes and exceptions. Only the Admin receives a notice. |
| Assisted | The Admin approves eligible changes or dismisses a proposal per stay. Approval checks the latest stay, rules, work and assignments again. |
| Automatic | Apply eligible changes and flag exceptions for the Admin. |

These rules schedule local work. They do not authorize channel actions. Use the reservation calendar for changes to a stay. An inquiry or availability block creates no jobs.

## Review and resolve changes

Each occurrence keeps its job ID, assigned team, checklist version, evidence instructions and supply list. Dates and access windows can move while work is pending. On each amendment, the scheduler also rechecks future assignments whose hours stayed the same. Check the latest decision for staffing conflicts. Replaying the same canonical revision preserves jobs, evidence and notices. The scheduler flags overlapping assignments, missing team members, nonexistent local times, and plans exceeding 512 housekeeping visits. Adjust the rules or correct the assignment, then retry any remaining exceptions. Dismissing a decision leaves existing jobs and readiness holds in place.

Cleaning requires checkout release. A generated inspection waits for validated cleaning. A pending check-in waits for the preceding stay's cleaning and required inspection on the same unit. A scheduling conflict for that turnover keeps the gate closed until the Admin corrects it. Existing property-wide required inspections and blocking claims still apply.

Cancellation and no-show withdraw untouched future work. If you selected a reservation job as a prerequisite for a manual job, the scheduler flags an exception and keeps the required work in place. A manual check-in keeps its cleaning, checkout and required inspection. A completed job stays on record. The scheduler protects manual overrides, work with recorded activity, claims or spending, and any job whose access window has started. Check with the Worker before resolving an exception, including when a device might still need to upload evidence. Existing job and inspection permissions apply to every record.

## API

Use the connecting Admin's current profile header with `GET` or `POST /api/v1/booking/accounts/{id}/operations?propertyId={property}`. The response includes the rule revision, property time zone, eligible people, rules and decisions. Each POST includes the current `revision`. A stale approval returns 409.

- Use `action: "save"` with `rules` containing `mode`, `everyDays`, `inspector`, `standards`, `checkinMode`, `checkoutAccess` and `services`. Each service has `workerId`, `at` (local HH:mm), `minutes` and a checklist `templateId` except for inspection.
- Use `action: "apply"` or `action: "dismiss"` with the decision's `event` ID to act on a proposal or exception.
- Affected profiles get one in-app notice per decision. The web workspace reads `GET /api/v1/schedule-notifications` and acknowledges a notice with `PUT /api/v1/notifications/{id}/read`. Notices contain no guest details. Workers and Inspectors open their assigned work through the usual jobs and inspections endpoints.
