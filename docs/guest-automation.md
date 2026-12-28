# Guest communication rules

Use synthetic guests and properties for rehearsals. Simulated accounts use mock receipts. Approved [Direct Reve](direct-bookings.md) accounts deliver native replies in My trips. Use the Direct Reve method for those accounts. Templates can use the saved public title, guest, arrival and departure. Private unit and reference fields block delivery. No paid service is needed.

## Configure a trigger

1. In **Booking accounts**, confirm a listing and unit. In **Routing and costs**, choose the property, select the Direct Reve method or enable the simulator for a demo, then authorize `message.send`. To send automatically, authorize `message.automate` with the same method, automatic mode and a daily limit. The lower of the two UTC daily limits applies.
2. Under **Guest communication**, select the same property and open **Templates and triggers**. Choose a trigger, mode and response window. For demos use only synthetic text and the approved variables `{{guest}}`, `{{property}}`, `{{unit}}`, `{{reference}}`, `{{arrival}}` and `{{departure}}`. Values come from the current conversation and reservation. The renderer substitutes values once. Internal notes and files are unavailable.
3. Choose **Approve version** to evaluate current eligible conversations and new events. **Save draft and pause** stops this trigger, including outstanding unsent proposals. Every save records a new version, the exact template variables, the Admin and the decision.
4. Check **Refresh reply schedule** for the assigned Admin, due time, response deadline and delivery status. Use **Review in guest inbox** to inspect a proposal and approve, decide or decline it. **Dismiss without sending** closes a blocked item without contacting the guest.

| Trigger | Schedule |
| --- | --- |
| Inquiry | First incoming message or recorded inquiry, once per pre-booking thread |
| Confirmation | First reservation event while the stay is confirmed |
| Arrival | Local arrival date plus the selected day offset, while confirmed |
| Departure | Local departure date plus the selected day offset |
| Follow-up | On or after local departure, once the stay is completed |

Choose offsets within 30 days and a response window from 1 minute to 7 days. The property automation time zone applies, then the selected job profile, then America/Santo_Domingo for native Direct or UTC for other accounts. The earliest of the response deadline, provider reply cutoff and retention cutoff applies. Check deadlines before approving a template on existing threads.

| Mode | Result |
| --- | --- |
| Manual | Staff decide on an inbox draft. |
| Observation | Log a preview without delivery. |
| Assisted | Require Admin approval for each proposed reply. |
| Automatic | Queue an eligible reply within the configured limits. |

Match the mode of `message.send`. A trigger may restrict an automatic route to a human decision or preview. Observation is always possible on an eligible mock method.

## Recovery and audit

The scheduler evaluates rules every minute and after a rule save. Moving a stay replaces affected unsent reminders. Cancellation, no-show or a paused rule stops pending reminders. At dispatch the inbox rechecks the approved version, guest, rendered message, stay, time window, method, permissions and limits. A change before dispatch can stop an already queued message. A confirmed or uncertain inbox reply dismisses a redundant inquiry template, including a proposal waiting for approval.

A blocked item records its first escalation to the responsible Admin. Missing variables, ambiguous recipients and overdue replies appear in the internal schedule. Resolve missing permissions, check the conversation or approve a corrected template. A changed recipient requires fresh review. Do not send another reply while the result is uncertain. The inbox checks the original receipt after reconnection. Audit entries in **Routing and costs** reference the schedule and version without copying the rendered text.

## API

Use the connecting Admin session and current `X-Reve-Profile`. GET or POST `/api/v1/booking/accounts/{id}/guest-rules?propertyId={property}` returns the time zone, message routing mode, current rules and schedule. A save includes the last seen version for that trigger, initially zero. A stale edit returns 409.

```json
{
  "action": "save",
  "rule": {
    "workflow": "arrival",
    "version": 0,
    "settings": {
      "approved": true,
      "mode": "assisted",
      "template": "Hello {{guest}}, welcome to {{property}} on {{arrival}}.",
      "at": "09:00",
      "days": -1,
      "minutes": 120
    }
  }
}
```

Use `inquiry`, `confirmation`, `arrival`, `departure` or `follow_up` as the workflow. Omit `at` and `days` for immediate triggers. Use `{"action":"dismiss","id":"<schedule UUID>"}` for blocked items. Inbox decisions use the same operation UUID and thread.

Run the synthetic scenarios against a dedicated PostgreSQL database with `REVE_TEST_DATABASE_URL=postgres:///reve_test go test ./server -run TestGuestRules -count=1`.
