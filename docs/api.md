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
