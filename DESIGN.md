---
name: Reve Android · Service Handover
description: Shared visual foundation for the five Android designs.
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

Service Handover supplies shared Android colors, typography, layout and controls in light and dark. Keep the property, current state and next available action together. Use the [role index](docs/roles/README.md) for each role’s master design, requirements and flows.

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

Center a single scrolling column up to 440 dp wide. Inset both sides by 16 dp, reduced to 12 dp through 350 dp. Keep 12 dp between page elements and 8 dp between related actions. Wrap filters and metadata before cutting off their labels. Protect the keyboard and system bar insets.

## Elevation & Depth

Separate flat list rows with fine dividers. A light panel groups one decision. Tinted notices keep the reason for a block close to the affected task. Reserve elevation for transient Material menus and dialogs. The browser frame shadow belongs to the preview.

## Shapes

Use pill actions, 10 dp filters, 8 dp inputs and thumbnails, 12 dp notices and chat bubbles, and 14 dp decision panels. The selected destination uses a capsule behind its icon. Keep row edges square.

## Components

- **Record rows** — Make the entire row tappable. Pair a bold title with property and state. Use a thumbnail or fallback for a property. Reserve a time column only for scheduled work.
- **Notices** — Name the affected record and explain a block or sync state in text. Keep a recovery action close to the reason.
- **Decision panels** — Show the evidence and terms before actions. After confirmation show the result and history.
- **Forms and navigation** — Keep persistent field labels, visible focus, Material press feedback and named controls. Use up to three account favorites, All and Settings. Combine authorized sections without a role picker. In guided workflows show step actions at the top and capture beside the image. Respect the platform animation settings.

Use the role masters for screen composition and actions.

- [Admin](docs/roles/admin/DESIGN.md) covers dispatch, handover, invitations, profiles and financial review.
- [Worker](docs/roles/worker/DESIGN.md) covers tasks, guided capture, claims and corrections.
- [Owner](docs/roles/owner/DESIGN.md) covers property activity, statements, approvals and notifications.
- [Inspector](docs/roles/inspector/DESIGN.md) covers assignments, findings and verification.

## Do's and Don'ts

- Do show why work is blocked and where the user can go next.
- Do keep the property visible when context changes.
- Don't announce readiness from an unsynced checklist step.
- Don't use color alone, hide currency or place several unrelated tasks inside one card.

## Supplies

Keep the expected balance with its currency above the daily confirmation. Put expected quantities beside editable counts. Separate claiming from Start work and show delivery and placement as distinct actions when required.

## Language

Put Language beside Appearance in Settings and before the credentials on sign-in and invitation screens. Show the active language in its own script. Mark one choice, including Follow system language. Use the existing secondary control and a list with a 48 dp minimum target. Allow long names to wrap. Mirror navigation for Arabic and keep identifiers, amounts and user writing readable in their own direction. Changing language keeps the current task and drafts open.
