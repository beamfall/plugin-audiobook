# Re-hydrate re-tagged books

Ticket: CORE-3021 (`queue:core:main`). Design: core-private `docs/design/audiobooks.md` §3.3 and
§8.2 (NEW-AB13); owner decisions in §9.

## Why

Hydration runs once per Media: the `audiobook-hydrated` marker is set and a re-tagged file keeps
its old author, narrator, series and genres beside the new ones, because the write only adds
what is absent. The Music plugin's fingerprint-keyed rehydrator already solves this through Core's
`app.HydrationRehydrator` seam.

## What Changes

- Declare the text Media field `audiobook-hydrated-fingerprint` (`HydratedFingerprintField`). Core
  records the hydration key there: the content fingerprint plus a digest of the mapped plan.
- Add `DecideHydrationWrite(recorded, current)`, the Music rule: nothing recorded writes
  absent-only (Fresh); an unchanged key, or no current fingerprint, skips; a changed key replaces
  the tag-derived values (Replace).
- Core's replace rewrites the Media's rows under the relation names the plan carries. Operator
  locks and operator removals still win, and sidecar rows survive.

## Non-goals

- The Core adapter: `cmd/beamfall/hooks_audiobook.go` implements `HydrationRehydrator` after this
  plugin change is released and repinned.
- A relation name the new plan no longer carries (every series tag removed, say) keeps its old
  rows; Core replaces only the names a plan carries.

## Failure modes

- Core's replace also drops unlocked rows another automated writer (a declarative scraper) wrote
  under `credited-on`, `contains-book` or `genre-of`. Owner decision §9.7 keeps scraper credits
  under tag writes, so the Core adapter must keep rows with a writer, or this stays unwired.
- A book hydrated before this change has no key recorded: its next hydration is Fresh and records
  one, so the first re-tag after that is the first replace.

## Acceptance evidence

`go test -run 'TestDecideHydrationWrite|TestHydratedFingerprintFieldDeclared' .`

## Rollback

Revert and retag; Core keeps pinning the previous release until it repins.
