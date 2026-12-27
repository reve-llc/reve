# Authorized channel conversation reads

Use [Guest inbox](guest-inbox.md) to open a mapped conversation from a verified notification. Check the property, account and original thread. **Check channel for messages** reads a page from the approved free adapter. When more messages are available, continue until the last page. **Refresh** only reloads the local history.

A question can arrive before any booking. Importing a message never reserves inventory. Keep the same provider thread when a later notification supplies a booking reference. Only an exact reservation on this mapping can supply the stay link. A conflict in the participant, message, reference, room or mapping requires checking the original channel.

## Operator checks

Use the existing production account binding in `REVE_BOOKING_SOURCES` and the approved HTTPS adapter. Retain the program, host consent, free terms, mapping list and reservation recovery permissions. Add only the approved operations to `approval.scopes`, then authorize the API again in Booking accounts. The saved grants and current binding must both permit the read.

- Combine `message.read` with `inquiry.read` for questions or `conversation.read` for linked threads. Add `attachment.read` only where private media is authorized. Sending needs separate approval and delivery status access.
- For Booking.com, require the mapped room's `MESSAGING` connection. Pre-booking access also requires `messaging_api_rtb_enabled`.
- For Vrbo, check inbox access, the exact owner, rental and manager, and each operation in `managerScopes`.
- For Expedia, repeat the operation grants on the exact allocation's `api` list.
- For Agoda, verify messaging enrollment, room API scopes and a readable entry in the thread directory. Only a thread with file permission can request or download media.
- For Airbnb, check the approved account and assignment. A calendar or forwarded message never authorizes an API operation.

The verified email template may include `Participant-ID` on a message or inquiry. Use the stable opaque guest ID from the channel. Omit it if unavailable. Never synthesize an identifier from a name or contact detail. A nonempty API page can bind an unassigned participant after matching the account, thread, listing, room, reference and author. A later identity mismatch rejects the entire page and suspends replies. Keep the old history available for comparison. Resolve the discrepancy in the original channel, then read a nonempty matching page to restore the verified identity. The ID remains private and follows the conversation's retention deadline.

## Free adapter contract

This is Reve's normalized contract. The operator is responsible for translating an authorized provider response and preserving channel identifiers. Keep the service credential on the server. Treat the URL and headers as private. Prevent request logging or redact query values and authorization.

Reve sends an authenticated GET to the configured adapter with `operation=message.read`, `channel`, `partnerAccount`, `propertyId`, `roomId` (the allocation ID for Expedia), `threadId`, `after`, `includeFiles` and `limit=50`. The adapter must check the current account and participant against the provider. Return only that guest's inbound records in ascending contiguous positions. A synthetic first page for an inquiry follows.

```json
{
  "channel": "airbnb",
  "partnerAccount": "sample-host",
  "propertyId": "listing",
  "roomId": "room",
  "threadId": "guest-thread",
  "participantId": "profile-1",
  "reference": "",
  "after": 0,
  "more": false,
  "messages": [
    {
      "position": 1,
      "messageId": "msg1",
      "revision": 1,
      "author": "Guest",
      "sentAt": "2026-12-26T10:00:00Z",
      "replyUntil": "2026-12-30T10:00:00Z",
      "retainUntil": "2027-01-26T10:00:00Z",
      "body": "Is the terrace open?"
    }
  ]
}
```

Return HTTP 200 with at most 4 MiB of JSON. Supply the current reference exactly, including the room component where applicable. Use an empty list at the end of the stream. A nonfinal page must contain at least one message. Send at most one optional base64 `file` per record, only if requested, up to 1 MiB of JPEG, PNG or PDF data. Never include unrelated records, signed download links or payment data.

The first position after a checkpoint must equal the checkpoint plus one. Save the page, its files and the new position together. A changed endpoint restarts at zero. Matching message IDs and revisions merge across API and verified mail. Identical files share one stored copy per message. Every display, search and download requires a currently permitted source for the relevant record. Revocation does not erase an independently authorized copy.

Run `go test -count=1 -run '^TestGuestSourceProviderPermissions$' ./server` with a disposable PostgreSQL database. The five local channel fixtures cover cross-room denial, conflicting participants, gaps, rollback, replay, attachment permissions and continued email access after API scope loss.
