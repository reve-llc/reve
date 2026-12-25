# Guest inbox

Open **Guest inbox** as the Admin who connected the channel. Your current property memberships and confirmed unit mappings determine which threads appear. The guest and connecting Admin are the participants in this pilot. Search covers the guest, channel, unit, property, conversation ID, booking reference and message text. Use **Communications** separately for internal property and job notes.

## Try a conversation

1. In **Booking accounts**, authorize the simulated API and confirm a listing and unit. Reauthorize older API connections if they lack `message.read` or `attachment.read`. Use synthetic details only.
2. In **Guest inbox**, open **Simulate an incoming message**. Enter the account and unit, conversation ID, fictional guest, message ID, original timestamp and text. Import another message using the same conversation and a new message ID.
3. Create an inquiry for that conversation on the [reservation calendar](reservations.md) using the same unit and guest. The thread keeps its history when the request is accepted, the guest checks out or the stay is cancelled. Follow the stay link to inspect its status. Use **Mark read** to clear the current unread count.
4. Open **Routing and costs** in **Booking accounts**. Enable the simulator and choose it for `message.send`. To send a file, select the same method and mode for `attachment.send`. The explicitly approved mock channel manager supports text only. The owner browser can address only its separate test thread. No guest communication leaves the simulator.
5. Propose a reply. Manual and assisted modes wait for confirmation or approval. Observation records the draft. Automatic mode queues an eligible reply within the daily limit. The scheduler checks the original route, recipient, permissions and deadline before delivery. Refresh to see the outcome.

An uncertain delivery may already have reached the simulated recipient. Use **Check receipt** to inspect the original delivery. The scheduler also checks uncertain receipts once a minute. A failed delivery displays a reason. Resolve it before proposing a new operation. Where a method is unavailable, verify access and use the provider inbox if permitted.

## Identity, files and deadlines

Reve identifies a conversation by channel account and external thread ID, independently of its booking. The same account, message ID and revision identify a single incoming record across the API and notification relay. Later revisions keep their original author and timestamp. Conflicting references or recipients require review. Do not reuse the conversation ID for another guest.

Only the connecting Admin with current access can read or search the thread and download its files. Incoming attachments also require the original method's attachment permission. Treat all downloaded files as untrusted. The pilot checks type and size and does not perform malware scanning.

Synthetic threads default to a seven-day reply window and up to 90 days of history. A supplied reply deadline replaces the default. Older messages cannot overwrite a later explicit deadline. The earliest retention deadline applies. Expired conversations disappear from reads immediately. The scheduler clears inbox message text, participant names, files and linked email content, retaining identifiers and receipt fingerprints for deduplication. Separate reservation records follow their own lifecycle. Live providers must supply verified limits before activation.

## API

Use the current Admin session and `X-Reve-Profile` with `/api/v1/booking/guest-inbox`.

| Request | Result |
| --- | --- |
| `GET` with optional `?q=` | Accessible conversations ordered by latest activity |
| `POST` | Import one simulated API message and return the local thread ID |
| `GET /{id}` | Thread, linked inquiry and stay, messages in chronological order, delivery states and reply limitations |
| `POST /{id}` | Apply an action and return the updated thread |
| `GET /{id}/files/{file}` | Private binary download using the current session |

Import each new or revised message with `connectionId`, `unitId`, provider `thread`, message `externalId`, positive `revision`, guest `author`, `sentAt` and `body`. Optional fields are `reference`, `replyUntil`, `retainUntil` and `file`. Times use RFC 3339. Files use base64 and must be JPEG, PNG or PDF up to 1 MiB. Message text is limited to 4,000 UTF-8 bytes.

For [verified email notifications](api.md#booking-email), include `Thread`, `Author` and `Sent-At` in the message template. Supply `Reply-Until` and `Retain-Until` when available. Use the same `Record` as the API message ID. Legacy notices can use an exact reservation reference. Without a verified thread and recipient, keep the notice for review.

Use `{"action":"read"}` to mark a conversation read. For a reply, send `action: "propose"`, a stable operation UUID in `id`, `body` and an optional `file`. Retry an interrupted request with the identical ID and payload. Reuse that ID with `decide`, `approve`, `decline` or `reconcile`. In synthetic tests, `fault: "lost"` drops the first acknowledgment and `fault: "reject"` simulates a rejected delivery.
