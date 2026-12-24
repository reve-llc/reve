# Product

<!-- impeccable:product-schema 1 -->

## Platform

android

## Users

Admins coordinate property work, assign inspections and review finances. Workers complete jobs, submit claims and correct issues. Owners review statements, agreements and spending for their properties. Inspectors verify assigned work and record findings.

## Product Purpose

Reve connects property work and evidence with approvals, charges and discussion. The goal is to reduce repetitive accounting work while keeping each charge traceable to its source and agreement. The Android app and web workspace use the same records and access rules.

## Operating Context

Workers repeat a property walkthrough one stop at a time. An Admin chooses a completed visit and keeps that reference until explicitly replacing it. At every stop show where to stand and the corresponding photo or playable video. Keep the example in view through live capture and review. Each workflow step has exactly one action. Accepting its live photo or video advances to the next stop.

Admins schedule workflow jobs and tasks manually or through reusable job profiles. Rules use guest stays or calendar times. Properties inherit Default unless an Admin selects a replacement. Tasks allow optional live evidence and a single completion action.

Admins can link checkout, cleaning and check-in work. A required inspection can keep check-in blocked after cleaning. Inspectors can save findings and photos against previously loaded assignments offline and retry after reconnecting. Workers can download jobs and save supported updates while offline. Queued work syncs after reconnecting. Owners can receive notifications for property activity.

## Capabilities and Constraints

One sign-in can have multiple roles. Display the backend role `manager` as **Admin**. The active role controls navigation and access. Keep worker claims separate from property statements. Inspectors see only their assigned checks and related messages, with no financial access. Distinguish job completion, inspection outcome, readiness, sync, posting and payment. The existing Android implementation uses Kotlin and Jetpack Compose.

## Evidence on Hand

The limited pilot uses Casa Maré and Villa Jacaranda. Existing documentation includes the Android workflow in README.md and the pilot in docs/limited-pilot.md. The browser comparison uses illustrative records from the original Android draft. The production web app is outside these phone design rules.

## Design Scope

Design for Android phones. Give Admin, Worker, Owner and Inspector equal attention. Use Service Handover for every role in light and dark appearance. Orchard remains a browser concept for comparison. Keep the job queue, property list, guest handover, inspections, claims, statements and spending decisions on separate screens.
