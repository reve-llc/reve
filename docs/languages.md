# Language resources

[The language registry](../web/src/i18n/locales.json) defines the 15 language tags and their native names. Keep its order in the Android locale config and picker arrays and the server’s Direct Reve language list. Run `python3 scripts/check-translations.py` from the repository root to check agreement. Run it with `--update-preview` to refresh the small offline browser prototype dictionary after changing Settings or navigation copy.

## Interface text

The web client imports a catalog when the user selects a language. Each catalog under [web/src/i18n/catalog](../web/src/i18n/catalog) has public, workspace and feedback sections plus sale listings keyed by primary code. Use `tr` with a literal English key and `quantity` for counts. Keep the same interpolation names in every language. Use `labelFor` only for controlled labels such as a state or a service type. Keep the original option value, URL, operation ID and form payload.

Android ships its own strings and plurals. Add keys in the base resources and each translated resource directory. Preserve indexed format arguments. Use `stringResource` in Compose and `systemLabel` for controlled messages in the system message array. Keep the operation and original error information in the queue until acknowledged. The app preference uses Android app languages from API 33 onward and local preferences on older devices.

Browser storage and the Android language selection are independent of sign-in. User names, private notes, instructions, messages and reviews remain verbatim. Do not add private content to a catalog or send it to a translation service.

## Listing content

Keep [portfolio.json](../web/src/rentals/portfolio.json) as the Spanish source. Match its paragraph order and amenity count. Compare prices, dimensions, room counts, furnishings, sale restrictions and geographic names with the source when editing. Keep the five example rentals in [catalog.ts](../web/src/rentals/catalog.ts). An edited Direct listing uses its own approved content.

In the [Admin editor](roles/admin/FLOWS.md#language), a translation records the exact source text last reviewed for that field. The draft can retain an older source for comparison. Publication omits stale or empty translations and removes the private source snapshots. The guest receives the published original when a field lacks current copy. A new trip keeps the published title and applicable policy translations alongside its original terms. Migration 070 leaves earlier trips intact.

## Review and release

The initial catalogs include machine translations prepared locally with M2M-100 and Helsinki-NLP OPUS-MT, manual edits and OpenCC script conversion. The clients use saved resources offline or from the web distribution. The automated checks cover resource structure, placeholders, quantities, listing coverage and selected numerical and location details. They cannot establish linguistic accuracy or commercial equivalence. Review the translated copy in context with fluent speakers, particularly booking policies, payments, inspection instructions and property terms.

Run the API, web and Android checks in [Verify](../.github/workflows/verify.yml). The language browser test uses simulated sessions and checks user text, filters, gallery state, role destinations, language changes, sign-out and persistence. For native verification follow the [screen guide](android-design.md#language-and-layout-direction). Check authenticated jobs, pending uploads and retries on a device as well as in the queue tests. Merge only through a reviewed pull request after the required checks pass. Use the normal release workflow.
