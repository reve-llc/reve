# Guest reviews

The pilot uses synthetic reviews and publication receipts. No guest messages, public posts or payment requests leave Reve.

## Review feedback

1. In **Booking accounts**, confirm a mapped unit. Open **Routing and costs** for that property, enable the simulator and choose it for `review.read`. Configure `review.respond` separately if public responses are permitted.
2. Open **Guest reviews → Simulate a review or revision**. Select the account and unit. Enter a fictional review ID, source revision, review date, rating and allowed text. Leave the reply deadline empty for read-only feedback. Only an exact reservation reference on the same account and unit creates a stay link. A conversation is optional.
3. Select an Admin under **Internal follow-up**. The connecting Admin starts as the responder. The assigned Admin can see this review, prepare a draft and record internal notes while a member of the property. Only the connecting Admin can change assignments or publish.
4. Choose **Compose public draft** and select approved phrases. Check the preview and save. The public response contains only these phrases. Internal notes, files, guest details and booking references stay private.
5. Propose the saved draft. Manual and assisted modes require a decision. Observation mode records the proposal. Automatic mode publishes eligible proposals within the configured daily limit. The server rechecks the route, source revision, response window and exact draft before publication.
6. Use **Simulate a lost acknowledgment** before proposing to exercise recovery. A pending response may already have been accepted. Choose **Check receipt** or let the next scheduler pass reconcile it. Refresh to see the verified actor, time and external response ID. A receipt lookup cannot post a second response.
7. Record the work and choose **Resolve** separately. Publication leaves internal follow-up open. Use **Open follow-up only** on the list to find unresolved feedback.

A higher source revision updates the review and keeps its assignment. Prior ratings and permitted text appear in **Review history**. A changed review invalidates an unapproved draft. Existing pending or verified publications remain tied to their original revision. The simulator treats withdrawal as final and clears the rating, review text, booking reference and reply window. It retains a tombstone, internal workflow and receipt audit history. A live connector must supply its own verified permissions, retention and withdrawal rules before activation.

## API

Use the current Admin session and `X-Reve-Profile`. Read the visible list at `GET /api/v1/booking/reviews`. Import a normalized simulator revision with POST to the same path. Use only provider-permitted text. Dates are RFC 3339.

```json
{
  "connectionId": "78000000-0000-4000-8000-000000000001",
  "unitId": "78000000-0000-4000-8000-000000000002",
  "externalId": "sample-review-1",
  "reference": "ABC",
  "revision": 1,
  "reviewedAt": "2027-05-07T10:00:00Z",
  "replyUntil": "2027-05-15T10:00:00Z",
  "rating": 4,
  "scale": 5,
  "body": "Please check the tap."
}
```

Use a higher revision and `withdrawn: true` for a withdrawal. Duplicate or older revisions cannot overwrite newer feedback. Conflicting content at the same revision requires review.

Read details at `GET /api/v1/booking/reviews/{id}`. POST actions to the same detail path with a unique operation UUID in `id`, the current local `version` and an `action`. Retry the original payload and UUID after a lost HTTP response.

| Action | Other fields |
| --- | --- |
| `assign` | `assignee` from the current property team |
| `note`, `resolve`, `reopen` | Internal `note` |
| `draft` | `phrases`, one zero-based index for each group in `options` |
| `propose` | Optional `lost` boolean for the simulator |
| `approve`, `decide`, `decline`, `reconcile` | Uses the stored proposal |

Run `go test -count=1 ./server -run TestGuestReviews` with `REVE_TEST_DATABASE_URL` pointing at an isolated PostgreSQL test database.
