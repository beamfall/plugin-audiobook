# Read Audiobookshelf sidecars

Ticket: CORE-3020 (`queue:core:main`). Design: core-private `docs/design/audiobooks.md` §8.2 (NEW-AB12).

## Why

Libraries managed by Audiobookshelf keep book metadata in sidecars beside the audio:
`metadata.json`, an OPF, `desc.txt` and `reader.txt`. Beamfall ignored them, so a book's
description, narrator and curated credits came only from embedded tags.

## What Changes

- Add `LocalSidecar`, `SidecarSignature`, `SidecarOwnedRelations` and the declared text Media
  field `sidecar-signature` (`SidecarSignatureField`) for Core's existing hydration sidecar seam
  (`app.HydrationSidecarMapper`).
- Values come from the book folder, per field, in Audiobookshelf's order: `metadata.json`, then
  the OPF, then `desc.txt` (description) and `reader.txt` (narrator). Core applies them at the
  locked local tier, so they beat embedded tags.
- The parse sets title, summary, year, the `narrator`, `publisher` and `isbn` Media fields, and
  author and narrator credits, series membership and genre links through the tag mapper's rules.

## Non-goals

- NFO and `.cue` sidecars (operator note, follow-up), and covers (CORE-3484).
- The Core adapter: `cmd/beamfall/hooks_audiobook.go` implements the seam after this plugin
  change is released and repinned.
