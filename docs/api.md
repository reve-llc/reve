# Workspace API

Both clients use the same HTTPS API at `/api/v1`. Responses are JSON except for empty `204` responses and media bytes. Request bodies use `Content-Type: application/json`. Record IDs are UUIDs. Times are RFC 3339 timestamps.

## Sessions

| Method and path | Request | Response |
| --- | --- | --- |
| `POST /session` | `{email, password}` | `201 {user}`. Sets the `reve_session` cookie with Secure, HttpOnly and SameSite=Strict. |
| `POST /native/session` | `{email, password}` | `201 {user, token}`. Send `Authorization: Bearer <token>` on subsequent requests. |
| `GET /session` | | `200 {user}` |
| `DELETE /session` | | `204`. Ends the server session and clears the browser cookie. |

A user is `{id, email, name, role}`. Roles are `owner`, `worker` and `manager`. Session credentials are opaque, expire in 12 hours and are stored hashed on the server. Android retains its credential in memory. A browser cannot read an authenticated response across origins.

## Properties and jobs

| Method and path | Response |
| --- | --- |
| `GET /properties` | An array of visible properties |
| `GET /properties/{id}` | One visible property |
| `GET /jobs` | An array of visible jobs. Optionally filter by `?propertyId=<id>`. |
| `GET /jobs/{id}` | One visible job |
| `GET /conversations/{id}` | Authorized conversation metadata `{id, propertyId, jobId?, subject}` |
| `GET /media/{id}` | Authorized image or video bytes, with single-range requests and HEAD supported |

A property is `{id, name, accessInstructions}`. A job is `{id, title, propertyId, propertyName, accessInstructions, workerName}`.

| Record | Owner | Worker | Manager |
| --- | --- | --- | --- |
| Property and job details | Own properties | Assigned jobs and the access instructions for their properties | Assigned properties |
| Property conversation | Own properties | | Assigned properties |
| Job conversation | | Assigned jobs | Assigned properties |
| Evidence media | Own properties | Assigned jobs | Assigned properties |

Job-linked conversations and media carry the same property ID as the job. The API applies permissions to every lookup, including direct links. An inaccessible record returns `404`, and list responses include only authorized records. Media responses use `Cache-Control: no-store` and carry the validated content type from the metadata. Storage keys, credentials and bucket URLs stay on the server.

## Invitations

| Method and path | Request | Response |
| --- | --- | --- |
| `POST /invitations` | `{email, role, propertyId}` | `201 {token, expiresAt}`. A manager can invite an owner or worker to an assigned property. |
| `POST /invitations/accept` | `{token, name, password}` | `204`. A name is required for a new account. Existing accounts use their current password and keep their role. |

A code is bound to an email address, role and property. It expires after 48 hours and can be accepted once. Issue manager invitations with the operator CLI. The invitation issuer must share the code privately with the intended person. Accepting a worker invitation adds property membership. The worker sees jobs only after assignment.

Errors include `{error}` with a message ready to show. Other API statuses include `400` for invalid fields, `401` for required or invalid authentication, `403` for an unauthorized action, `415` for an unsupported content type and `429` for a temporarily busy authentication service.

## Job scheduling and checklists

Managers can reuse their checklist templates across assigned properties. A template has a title and service type. Creating a template publishes version 1. Each later publication adds an immutable version. The template list returns the latest version of each template. Each step contains a title and optional instructions and is ordered by position within its version.

| Method and path | Request | Response |
| --- | --- | --- |
| `GET /checklist-templates` | | Latest version of each template authored by the signed-in manager |
| `POST /checklist-templates` | `{title, serviceType, steps: [{title, instructions}]}` | `201` with the first version |
| `POST /checklist-templates/{id}/versions` | `{previousVersion, steps: [{title, instructions}]}` | `201` with the new version. A stale previous version returns `409`. |
| `GET /properties/{id}/workers` | | An array of eligible property workers `{id, name}` |
| `GET /properties/{id}/checklist-settings/{service}` | | `{instructions, problemSpots}`, empty before configuration |
| `PUT /properties/{id}/checklist-settings/{service}` | `{instructions, problemSpots: [string]}` | `200` with the saved instructions and recurring problem spots |
| `POST /jobs` | `{title, propertyId, workerId, checklistVersionId, accessStart, accessEnd, scheduledAt}` or the same fields with `guestArrivalAt` and `leadMinutes` in place of `scheduledAt` | `201` with the assigned job |

Checklist versions are `{id, templateId, title, serviceType, version, steps}`. A service type entered as `Guest checkout` is stored as `guest_checkout`. Property checklist instructions belong to the property and service type, and managers assigned to that property can update them.

A scheduled job adds `schedule` and `checklist` to the job response. A schedule contains `accessStart` and `accessEnd`. Manual schedules also contain `scheduledAt` within that window. Arrival-relative schedules contain `guestArrivalAt`, a positive `leadMinutes`, and a server-computed `dueAt`. Clients display those timestamps in the device time zone. The assigned checklist includes its exact version plus `propertyInstructions` and `problemSpots` as captured at assignment. The job also preserves the property's access instructions from assignment. Jobs created before scheduling was introduced have no schedule or assigned checklist.

Managers can only schedule an eligible worker at an assigned property. A worker can see the scheduled job through the existing job list and details after assignment. Existing property, conversation, and media boundaries also apply to scheduled jobs.
