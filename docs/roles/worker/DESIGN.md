---
name: Reve · Worker
description: Complete assigned work, capture evidence and follow claims.
---

# Worker master design

[All roles](../README.md) · [Requirements](REQUIREMENTS.md) · [Flows](FLOWS.md)

## Overview

Open on the next assigned job. Once a visit starts, the person holding the phone needs to see where to stand, what to capture and whether the last action reached Reve.

## Layout

Use [Service Handover](../../../DESIGN.md) in light and dark on Android. Suggest **My jobs · Claims · Chat** as favorites. Use All and Settings for other destinations. Open **Inspections** from All. Inside a walkthrough put actions above the step and lock unrelated tabs. Let instructions and examples scroll independently of those actions.

The [web workspace](../../../web/src/workspace-routes.tsx) opens on **Jobs**. Reach supplies and claims through a job. Inspections and Chat have their own navigation. The downloaded queue and offline recovery below belong to Android.

## Components

| Screen | Reading order and action |
| --- | --- |
| My jobs | Group by day. Show time only when scheduled, then job title, property, state and download or sync text. Make the entire row tappable. Preserve filters after opening a job. |
| Job and visit | Put access restrictions near the affected action. Give Visit, Supplies and claims, and evidence history separate space. Pair arrival and departure times with their individual sync states. |
| Task | Lead with instructions. Offer optional live photo or video. Pin **Back**, **Done** and **Job options** at the top. Omit step numbers, standing positions and reference matching. |
| Walkthrough | Show one step number and title, standing position, then one uncropped reference or playable clip above the camera. Keep directions and reference visible while reviewing the new take. |
| Capture | Pin **Back**, the current action and **Job options**. During capture and review place **Cancel** or **Retake** beside the primary action. Give the new image or video its own preview. |
| Claims | Start with assigned and downloaded jobs by title and property. Open **Supplies and claims**. Group quantities, authorization, receipt and reimbursement with the related claim. |
| Correction and chat | Show the original finding before the correction field. Put **Request verification** with that response. Identify the job or inspection before the message composer. |

[Preview a walkthrough](../../../prototype/reve-android/index.html?design=handover&scene=worker) · [Task](../../../prototype/reve-android/index.html?design=handover&scene=task) · [Claims](../../../prototype/reve-android/index.html?design=handover&scene=claims)

## Check a purchase

[Try check a purchase](../../../prototype/reve-android/index.html?scene=receipt). Follow the [guided interaction rules](../guided-work.md).

## Supplies

Put the daily amount above its decisions. Keep expected counts beside the visit. Separate Available work from My work and show the item, location and remaining quantity. See [Storage and fulfillment](../../stock.md).

## Reservation jobs

Keep the assigned job, its schedule and sync state together. Present Worker reports under **Supplies and claims** on the job. Keep guest cases and review responses in the Admin workspace.

## Language

Translate visit controls and sync state. Keep the assigned instructions, checklist titles and personal notes verbatim.
