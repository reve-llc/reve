# Repository instructions

Read and follow [AGENT.md](AGENT.md) for Git and production release rules.

## Android design review

For every Android UI or phone prototype change, use `$impeccable`. Run its
`context --target <changed screen>` in the repo root, then read [PRODUCT.md](PRODUCT.md),
[the shared screen guide](docs/android-design.md) and the relevant master designs.

- Use [Service Handover](DESIGN.md) for all Android screens in light and dark
  appearance. [Orchard](docs/orchard/DESIGN.md) is a browser concept only.
  Review both designs when changing their shared prototype interactions.
  The public web app has a separate design scope.
- Keep colors, shapes and type in `PhoneTheme.kt`. Reuse the existing components.
  Update affected master files, Impeccable sidecars and the comparison prototype
  together when changing a design rule or shared interaction.
- Before opening a PR, follow the [review checklist](docs/android-design.md#review-checklist).
  Report the roles, designs, appearances and device sizes inspected, with any
  verification gaps. Distinguish browser prototypes from native captures.
