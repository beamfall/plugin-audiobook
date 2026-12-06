# Harden audiobook ingestion boundaries

Ticket: CORE-199 security and scale follow-up.

## Why

Document normalization is already byte/character/shape bounded and performs no I/O, but the
Audiobookshelf migration source still accepts an attacker-controlled filesystem path and JSON
shape. It reopens that path across validation passes, follows symlinks, recursively skips unknown
JSON, and permits conflicting item-id path mappings. Those properties can turn a local import into
a file-confusion, stack/CPU/memory exhaustion, or cross-library path-substitution boundary.

## What changes

- Open exactly one regular, non-symlink export file and reuse that descriptor for every pass.
- Bound JSON nesting, item/progress records, identifiers and paths; check cancellation while
  skipping unknown values as well as while emitting progress.
- Reject traversal-bearing/control-containing paths and conflicting mappings for one external id.
- Make the compatibility Items API collect the same bounded streaming implementation.
- Keep unsupported archives, PDF and XML fail-closed; add no process execution, network fetch,
  temporary file or durable document storage capability.

## Impact

- Affected capability: Audiobookshelf export-file migration and transient document ingestion.
- Existing ordinary exports remain compatible. Symlinks, special files, over-quota/deep JSON and
  ambiguous or traversal-bearing paths are rejected before any item is emitted.
