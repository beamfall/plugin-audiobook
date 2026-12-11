# Read Audiobookshelf's folder-name grammar

Ticket: CORE-3483 (`queue:core:main`).

## Why

Untagged books took the raw book folder name as their title, author and noise included
(`Amy Poehler - Yes Please`, `Spare (Unabridged)`, `The Road [V0] (What.cd)`), and series,
positions, years, ASINs, ISBNs and narrators written in folder names were ignored.
Audiobookshelf's folder grammar is the reference behaviour.

## What Changes

- Add a pure parser, `parseFolderName`, for one book folder name: bracket groups anywhere
  (`{Narrator}`, `[ASIN]`, `[ISBN]`, `(1994)`, `(Unabridged)`, `[Series, Book 2]`,
  `(Series #2)`, format noise), trailing noise (`- mp3`, `_mp3`), a year segment, a leading
  series position (`1 - Title`, `Book 1 - Title`, `Vol. 1 - Title`, `1. Title`), the author
  segment (decided by the tag author or author folder, else by which end reads as a name;
  `Title by Author` too) and `Title - Subtitle`.
- Book folder titles use it. `Parse` fills `Sequence`, `Year` and the `asin`/`isbn` search hints
  from it, `ParseMediaFields` fills `narrator` and `isbn`, and `MapHydration` adds author and
  narrator credits and the series relation from it, each only when no tag supplies the value.

## Non-goals

- No new Media field for ASIN or abridgement; ASIN travels as a search hint.
- The author folder still does not name the author on its own.
