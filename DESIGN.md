---
name: Reve Android · Service Handover
description: Property work, inspections and finance for Admin, Worker, Owner and Inspector.
colors:
  surface: "#fbf9f3"
  panel: "#fffdf9"
  ink: "#262239"
  secondary: "#5c5267"
  mast: "#2e2540"
  mast-ink: "#f9f5ff"
  mast-secondary: "#e2d7ef"
  brand: "#dfc7fc"
  line: "#dcd4df"
  rail: "#f1edf5"
  active: "#653a98"
  active-ink: "#ffffff"
  selected: "#e9def7"
  warning: "#842e13"
  warning-bg: "#fae2d4"
  ready: "#205a48"
  ready-bg: "#e0efe5"
  outline: "#827588"
  dark-surface: "#262130"
  dark-panel: "#302938"
  dark-rail: "#2b2435"
  dark-ink: "#f7edf9"
  dark-secondary: "#d3bed5"
  dark-line: "#54475f"
  dark-active: "#d8b6fa"
  dark-active-ink: "#322043"
  dark-selected: "#463359"
  dark-mast: "#191420"
  dark-mast-ink: "#f9f2fe"
  dark-warning: "#ffc0a5"
  dark-warning-bg: "#54291c"
  dark-ready: "#ade4c9"
  dark-ready-bg: "#233e32"
  dark-brand: "#dfc7fc"
  dark-outline: "#a192aa"
typography:
  screen-title:
    fontFamily: "Hanken, Roboto, system-ui, sans-serif"
    fontSize: "1rem"
    fontWeight: 700
    lineHeight: 1.5
  section-title:
    fontFamily: "Hanken, Roboto, system-ui, sans-serif"
    fontSize: "1.43rem"
    fontWeight: 720
    lineHeight: 1.18
    letterSpacing: "-.023em"
  status:
    fontFamily: "Hanken, Roboto, system-ui, sans-serif"
    fontSize: ".8rem"
    fontWeight: 710
    lineHeight: 1.14
  body:
    fontFamily: "Hanken, Roboto, system-ui, sans-serif"
    fontSize: "1rem"
    fontWeight: 400
    lineHeight: 1.5
  orchard-screen-title:
    fontFamily: "Bitter, serif"
    fontSize: "1rem"
    fontWeight: 700
    lineHeight: 1.5
rounded:
  filter: "10px"
  control: "24px"
  handover-note: "12px"
  preview-frame: "22px"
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
    rounded: "{rounded.input}"
    padding: "8px"
  nav-selected:
    backgroundColor: "{colors.selected}"
    textColor: "{colors.ink}"
  action-panel:
    backgroundColor: "{colors.panel}"
    rounded: "{rounded.panel}"
    padding: "17px"
  handover-note:
    backgroundColor: "{colors.warning-bg}"
    textColor: "{colors.warning}"
    rounded: "{rounded.handover-note}"
    padding: "12px"
---

# Service Handover

## Overview

Service Handover is the Android design for all four roles in light and dark appearance. A person opening a job should see the property, the current state and the next available action together. Admins can trace a blocked arrival to the work or inspection it depends on. Workers can distinguish a saved step from a confirmed one. Owners can trace a charge to its agreement. Inspectors can review findings before passing work or requesting a correction.

Follow the [screen guide](docs/android-design.md) and use Hanken Grotesk throughout the Android app. The [Orchard concept](docs/orchard/DESIGN.md) lives in the browser comparison. Its title token above lets Impeccable recognize Bitter in that prototype.

## Colors

- **Plum and ivory** frame the workspace. Use `mast` and `mast-ink` for the app bar, `surface` and `ink` for the reading area, and `secondary` for supporting text.
- **Violet** (`active`) identifies primary actions, links and work in progress. The lavender `selected` background marks active destinations. The lighter `rail` separates navigation and informational messages from the page.
- **Terracotta** (`warning`) marks a block, flag or error. **Green** (`ready`) signals readiness or completion. Pair each with its matching background on notices. Always say what happened in text.
- Map `line` to dividers and the stronger `outline` to interactive boundaries. Use the corresponding `dark-` tokens for dark appearance. Android applies these pairs through `PhoneColors.material`.

## Typography

Use the bundled Hanken Grotesk family. The frontmatter describes browser equivalents. In Compose use the following roles, in scalable sp.

| Role | Size / line height | Weight | Use |
| --- | --- | --- | --- |
| headlineSmall | 24 / 32 | 700 | Reve wordmark |
| titleLarge | 22 / 28 | 700 | Section or requested amount |
| titleMedium | 16 / 24 | 700 | Top bar page title and record titles |
| bodyLarge / bodyMedium | 16 / 24 or 14 / 20 | 400 | Instructions and context |
| labelMedium | 12 / 16 | 600 or 700 | State, tab or tabular time |

## Layout

Center a single scrolling column up to 440 dp wide. Inset both sides by 16 dp, reduced to 12 dp through 350 dp. Keep 12 dp between page elements and 8 dp between related actions. Place the schedule action beside the date when it fits. Wrap filters and metadata before cutting off their labels. Protect the keyboard and system bar insets.

## Elevation & Depth

Separate flat list rows with fine dividers. A light panel groups one decision. Tinted notices keep the reason for a block close to the affected task. Reserve elevation for transient Material menus and dialogs. The browser frame shadow belongs to the preview.

## Shapes

Use pill actions, 10 dp filters, 8 dp inputs and thumbnails, 12 dp notices and chat bubbles, and 14 dp decision panels. The selected destination uses a capsule behind its icon. Keep row edges square.

## Components

- **Invitations** — Let an Admin invite a Worker, Owner or Inspector by QR code, link or email. Keep the role and property visible. Label the comparison as a preview and never issue a real code there.

- **Queue** — Lead with a 43 dp minimum time column. A bold title sits above property and status. Add a claim count or download state on its own line. Make the entire row tappable.
- **Guest handover** — Pair arrival time with the property, follow with the gate explanation and connect the linked jobs vertically in sequence. Only actionable steps carry a chevron.
- **Job profiles** — Show each rule’s job title, trigger, schedule and assignment. Identify the inherited profile or property override. Show unassigned work under Needs attention.
- **Task** — Show instructions and optional live evidence. Pin Back and Done at the bottom. Reserve step numbers, positions and reference matching for workflows.

- **Guided walkthrough** — Require one action per workflow step. Choose either Photo or Video. Accepting the capture advances or finishes the visit. Show one stop, where to stand and the Admin’s chosen photo or playable video. Keep the example above the live camera and the new take. Pin Back, the current action and Job options to the bottom above system navigation. Scroll the instructions and example independently. During capture and review, keep Cancel or Retake beside the primary action at the bottom. Never offer a gallery picker. Separate entry restrictions and pending sync from step progress. Only an Admin can replace the reference from a completed visit.
- **Inspections** — Group each property, job, state and checklist with its evidence. Use a blocked notice for **Required before check-in**. Keep a locally saved finding and **Retry sync** visible until confirmed. A worker correction still needs an Inspector’s decision.
- **Finance** — Group balances by currency. Show opening balances, owner transfers and refunds separately from net income, expenses, fees and outstanding amounts. Apply a reversal to its original subtotal. Expand an entry in place for its reference, evidence, fee, agreement and discussion. Keep spending requests in Owner → Approvals.
- **Claims** — Show the Worker’s assigned and downloaded jobs by title and property. Open the selected job’s supplies and claims.
- **Spending** — Show property, amount, status, category and reason before decision controls. Fill the approval button and outline decline. Preserve quote, rule, notes and history where available.
- **Forms and navigation** — Keep persistent field labels, visible focus, Material press feedback and named controls. Place the page title opposite Reve in the top bar. Allow two lines and keep the full title accessible. Show it once. Show **More → Role** for accounts with multiple roles. Mark the active role and offer only assigned roles. Respect the platform animation settings.

## Do's and Don'ts

- Do show why work is blocked and where the user can go next.
- Do keep the property visible when context changes.
- Don't announce readiness from an unsynced checklist step.
- Don't use color alone, hide currency or place several unrelated tasks inside one card.
