---
name: Reve · Inspector
description: Check assigned work, document findings and verify corrections.
---

# Inspector master design

[All roles](../README.md) · [Requirements](REQUIREMENTS.md) · [Flows](FLOWS.md)

## Overview

Start with the assigned checks. Keep the standards, earlier findings and decision on the same assignment so the Inspector can compare a correction with the original issue.

## Layout

Use [Service Handover](../../../DESIGN.md) in light and dark on Android. Suggest **Inspections · Findings · Chat** as favorites. Use All and Settings for other destinations. Reserve room for the long Inspections label at compact widths. Settings holds shared account and appearance controls.

On [web](../../../web/src/inspections.tsx), **Inspections** is the sole workspace destination. Expand the history and send a message within the assignment. Use the labeled JPEG input for evidence. Separate Findings and Chat tabs and offline retries belong to Android.

## Components

| Screen | Reading order and action |
| --- | --- |
| Inspections | Lead with property, job and state. Keep the checklist and known issues beside **Required before check-in**. Use a warning notice while the requirement remains open. |
| Finding | Group note, severity and evidence with the assignment. Show a legible upright photo. Stack **Pass inspection** and **Request correction** below the finding when eligible. Separate maintenance reporting. |
| Findings | Include checks with history or a locally saved finding. Group author, action, severity, note and photo per event. Place the saved action and **Retry sync** together until confirmed. |
| Chat | Name the assigned check. Keep inspection messages within the team. Use a message field distinct from the finding decision. |

Use “No inspections assigned” for an empty queue and “No findings yet” for an empty history. Show a load error and refresh action if records could not be retrieved.

[Preview the turnover check](../../../prototype/reve-android/index.html?design=handover&scene=inspector)

## Check the terrace

[Try check the terrace](../../../prototype/reve-android/index.html?scene=compare). Follow the [guided interaction rules](../guided-work.md).

## Language

Translate severity choices and verification controls while keeping the inspector’s own description visible.
