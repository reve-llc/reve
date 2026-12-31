---
name: Reve Android · Orchard
description: A phone workspace with Bitter headings, tabular times and pear green selection.
colors:
  surface: "#f0f7fb"
  panel: "#ffffff"
  rail: "#deedf4"
  ink: "#122e40"
  secondary: "#425c69"
  line: "#b9ced8"
  active: "#005770"
  active-ink: "#ffffff"
  selected: "#d7f187"
  mast: "#113647"
  mast-ink: "#f3fcff"
  warning: "#932d20"
  warning-bg: "#ffe5dc"
  ready: "#125b44"
  ready-bg: "#d3f2e4"
  brand: "#d7f187"
  outline: "#587781"
  dark-surface: "#0d212b"
  dark-panel: "#183440"
  dark-rail: "#132c39"
  dark-ink: "#e3f4fc"
  dark-secondary: "#b2cdd8"
  dark-line: "#365463"
  dark-active: "#94d9f4"
  dark-active-ink: "#052f40"
  dark-selected: "#334d15"
  dark-mast: "#091b23"
  dark-mast-ink: "#e3f4fc"
  dark-warning: "#ffbaae"
  dark-warning-bg: "#552320"
  dark-ready: "#a1e3c9"
  dark-ready-bg: "#153f36"
  dark-brand: "#d7f187"
  dark-outline: "#88aab5"
typography:
  screen-title:
    fontFamily: "Bitter, serif"
    fontSize: "1rem"
    fontWeight: 700
    lineHeight: 1.5
    letterSpacing: "-.018em"
  section-title:
    fontFamily: "Bitter, serif"
    fontSize: "1.375rem"
    fontWeight: 700
    lineHeight: 1.18
    letterSpacing: "-.018em"
  time:
    fontFamily: "Hanken, Roboto, system-ui, sans-serif"
    fontSize: "1rem"
    fontWeight: 700
    fontFeature: "tnum"
  body:
    fontFamily: "Hanken, Roboto, system-ui, sans-serif"
    fontSize: "1rem"
    lineHeight: 1.5
  status:
    fontFamily: "Hanken, Roboto, system-ui, sans-serif"
    fontSize: ".8rem"
    fontWeight: 710
    lineHeight: 1.14
rounded:
  control: "24px"
  filter: "10px"
  handover-note: "12px"
  panel: "14px"
  input: "8px"
spacing:
  filter-gap: "8px"
  screen-inset: "16px"
  screen-inset-small: "12px"
components:
  button-primary:
    backgroundColor: "{colors.active}"
    textColor: "{colors.active-ink}"
    rounded: "{rounded.control}"
    padding: "6px 16px"
  button-secondary:
    textColor: "{colors.active}"
    rounded: "{rounded.control}"
    padding: "6px 16px"
  form-input:
    backgroundColor: "{colors.surface}"
    textColor: "{colors.ink}"
    rounded: "{rounded.input}"
    padding: "8px"
  filter-selected:
    backgroundColor: "{colors.selected}"
    textColor: "{colors.ink}"
    rounded: "{rounded.filter}"
    padding: "4px 11px"
  nav-selected:
    backgroundColor: "{colors.selected}"
    textColor: "{colors.ink}"
  queue-time:
    textColor: "{colors.active}"
    typography: "{typography.time}"
  handover-note:
    backgroundColor: "{colors.warning-bg}"
    textColor: "{colors.warning}"
    rounded: "{rounded.handover-note}"
    padding: "12px"
  handover-note-ready:
    backgroundColor: "{colors.ready-bg}"
    textColor: "{colors.ready}"
    rounded: "{rounded.handover-note}"
    padding: "12px"
  action-panel:
    backgroundColor: "{colors.panel}"
    textColor: "{colors.ink}"
    rounded: "{rounded.panel}"
    padding: "17px"
---

# Design System for Reve Android · Orchard

## Overview

**Creative North Star: "Orchard"**

Admins scan the day by time. Workers find their next step or claim. Owners can trace a charge and Inspectors can see what still needs a correction. Bold serif headings identify the screen. Closely spaced rows keep the work and its status together.

Preview Orchard in the [browser comparison](../../prototype/index.html). It explores the same [role flows](../android-design.md) as [Service Handover](../../DESIGN.md), the only design in the Android app. The colors and measurements below describe the concept. Frontmatter dimensions and type use CSS units.

**Key Characteristics:**

- A pear green house mark sits beside Reve on a dark blue bar.
- Bold tabular times align across the job queue and handover steps.
- An icon and a short label identify each job state.

## Colors

- **Primary.** Use deep blue for times, links and filled actions (`active`). Pair filled actions with `active-ink`. Use pear green for the mark (`brand`) and selections (`selected`).
- **Status.** Pair rust with peach for blocked work (`warning`, `warning-bg`) and green with mint for readiness (`ready`, `ready-bg`).
- **Neutral.** Use pale sky for the page (`surface`), white for the request summary (`panel`) and blue grey for bottom navigation (`rail`). Use `ink` for names, `secondary` for context, `line` for dividers and `outline` for controls. Pair `mast` with `mast-ink`.

In dark appearance switch every role to its `dark-` counterpart. Action blue becomes light, the selection fill becomes olive and the mark stays bright.

## Typography

Use Bitter Bold for Reve, screen titles (16sp with 24sp line height), section headings and request amounts. Use Hanken Grotesk for rows, controls and body copy.

**The Time Column Rule.** Give each queue time at least 52dp and use bold tabular figures. Keep the same weight and color when the time moves to the right of a handover step.

## Layout

Center one scrolling column (440dp maximum). Use 16dp side insets, reduced to 12dp at widths up to 350dp. Leave 12dp between sections. Let filters wrap. Let Schedule job wrap below the date when it needs more space.

## Elevation & Depth

Separate flat rows with fine lines. Tint notices and outline the request summary. In the browser, shadows distinguish the section menu, transient notice and outer phone preview. Only animate the menu when motion preferences allow it.

## Shapes

Use pill buttons, circular handover markers and rounded rectangles for property thumbnails (8dp), filters (10dp), notices (12dp) and request summaries (14dp).

## Components

- **Invitations** — Let an Admin invite a Worker, Owner or Inspector by QR code, link or email. Keep the role and property visible. Label the comparison as a preview and never issue a real code there.

- **Navigation.** Use up to three account favorites, All and Settings. Combine authorized sections without a role picker. In guided workflows show step actions at the top and capture beside the image. Highlight the current tab with a capsule behind its icon (50 × 28dp) and a bold label. Details use Back.
- **Admin.** Lead each job row with the time. On Guest handover, explain entry readiness above the linked steps. Connect their markers with a fine vertical line.
- **Job profiles** — Show each rule’s job title, trigger, schedule and assignment. Identify the inherited profile or property override. Show unassigned work under Needs attention.
- **Task** — Show instructions and optional live evidence. Place Back and Done at the top. Reserve step numbers, positions and reference matching for workflows.

- **Guided walkthrough** — Require one action per workflow step. Choose either Photo or Video. Accepting the capture advances or finishes the visit. Show one stop, where to stand and the Admin’s chosen photo or playable video. Keep the example above the live camera and the new take. Use up to three account favorites, All and Settings. Combine authorized sections without a role picker. In guided workflows show step actions at the top and capture beside the image. Never offer a gallery picker. Separate entry restrictions and pending sync from step progress. Only an Admin can replace the reference from a completed visit.
- **Owner.** Pair property names with cropped thumbnails (76 × 56dp) or a house icon. Give the spending summary 16dp of padding. On a pending request, follow the decision note with a filled Approve request button and an outlined Decline request button.
- **Inspections.** Put the check-in requirement above the checklist and previous findings. Use the warning tint until the inspection passes. Keep Severity, Findings and the simulated photo together. Stack Pass inspection and Request correction below them.
- **Finance.** Use a Bitter heading for the available balance. Separate the contribution, supplies, markup and outstanding amount with fine dividers. Let tabular amounts wrap with their currency. Open the supplier row for the charge explanation and discussion.
- **Claims.** Pair the sample receipt status and amount with the Worker’s job. Keep Review inspection below them.
- **Fields.** Use labeled, outlined fields. The prototype shows keyboard focus with a 2px outline offset by 3px.

## Do's and Don'ts

- **Do** keep text labels visible when an icon changes color.
- **Do** preserve the time column when a job title wraps.
- **Don't** use a selected filter to indicate that entry is ready.
- **Don't** treat a locally saved step as confirmation that it has synced.

## Supplies

Keep the expected balance with its currency above the daily confirmation. Put expected quantities beside editable counts. Separate claiming from Start work and show delivery and placement as distinct actions when required.

## Language

In the comparison, place Language beside Appearance in Settings. Use the active language’s own name, offer Follow system language and keep each pane’s choice separate. Mirror navigation in Arabic. Let names wrap without covering the next control.
