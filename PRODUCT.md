# Product

<!-- impeccable:product-schema 1 -->

## Platform

android

## Users

Each Android role has its own master design, requirements and flows in the [role index](docs/roles/README.md).

- [Admin](docs/roles/admin/DESIGN.md) coordinates property work, assigns inspections and reviews finances.
- [Worker](docs/roles/worker/DESIGN.md) completes jobs, submits claims and corrects issues.
- [Owner](docs/roles/owner/DESIGN.md) reviews statements, agreements and spending for assigned properties.
- [Inspector](docs/roles/inspector/DESIGN.md) verifies assigned work and records findings.

- [Accountant](docs/roles/accountant/DESIGN.md) reconciles records with Admin permissions.

## Product Purpose

Reve connects property work and evidence with approvals, charges and discussion. The goal is to reduce repetitive accounting work while keeping each charge traceable to its source and agreement. The Android app and web workspace use the same records and access rules.

## Operating Context

A property visit connects the [Admin’s schedule](docs/roles/admin/FLOWS.md), the [Worker’s walkthrough](docs/roles/worker/FLOWS.md), the [Inspector’s check](docs/roles/inspector/FLOWS.md) and the [Owner’s review](docs/roles/owner/FLOWS.md). A required inspection can keep check-in blocked after cleaning. Workers and Inspectors can save supported work offline on Android and sync after reconnecting.

## Capabilities and Constraints

One sign-in can have multiple roles. Display the backend role `manager` as **Admin**. Use up to three account favorites, All and Settings. Combine authorized sections without a role picker. In guided workflows show step actions at the top and capture beside the image. Keep worker claims separate from property statements. Inspectors see only their assigned checks and related messages, with no financial access. Distinguish job completion, inspection outcome, readiness, sync, posting and payment. The existing Android implementation uses Kotlin and Jetpack Compose.

## Evidence on Hand

The limited pilot uses Casa Maré and Villa Jacaranda. Existing documentation includes the Android workflow in README.md and the pilot in docs/limited-pilot.md. The browser comparison uses illustrative records from the original Android draft. Web uses separate styles. The [Guest master](docs/roles/guest/DESIGN.md) covers public rentals and direct trips outside the workspace.

## Design Scope

Design for Android phones. Give Admin, Worker, Owner and Inspector equal attention. Use Service Handover for every role in light and dark appearance. Orchard remains a browser concept for comparison. Keep the job queue, property list, guest handover, inspections, claims, statements and spending decisions on separate screens.
