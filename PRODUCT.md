# Product

<!-- impeccable:product-schema 1 -->

## Platform

android

## Users

Property managers coordinate scheduled service, check-ins, staffing and follow-ups. Workers carry out assigned jobs at properties and record their progress. Owners review activity and make spending decisions for assigned properties.

## Product Purpose

Reve keeps property work, job evidence, spending requests, received income and messages in one property operations workspace. The Android app and web workspace use the same records and access rules.

## Operating Context

Workers repeat a property walkthrough one stop at a time. A manager chooses a completed visit and keeps that reference until explicitly replacing it. At every stop show where to stand and the corresponding photo or playable video. Keep the example in view through live capture and review. Each workflow step has exactly one action. Accepting its live photo or video advances to the next stop.

Managers schedule workflow jobs and tasks manually or through reusable job profiles. Rules use guest stays or calendar times. Properties inherit Default unless a manager selects a replacement. Tasks allow optional live evidence and a single completion action.

Managers can link checkout, cleaning and check-in work. A linked prerequisite can block entry. Workers can download jobs and save supported updates while offline. Queued work syncs after reconnecting. Owners can receive notifications for property activity.

## Capabilities and Constraints

One sign-in can have Manager, Owner and Worker roles. The current role controls navigation, property memberships and job permissions. Preserve the difference between a job's work phase, a readiness block and a sync state. The existing Android implementation uses Kotlin and Jetpack Compose.

## Evidence on Hand

The limited pilot uses Casa Maré and Villa Jacaranda. Existing documentation includes the Android workflow in README.md and the pilot in docs/limited-pilot.md. The browser comparison uses illustrative records from the original Android draft. The production web app is outside these phone design rules.

## Design Scope

Design for Android phones. Give Manager, Owner and Worker equal attention. Use Service Handover for every role in light and dark appearance. Orchard remains a browser concept for comparison. Keep the job queue, property list, guest handover, and spending decisions on separate screens.
