## Why

CORE-3660 lets listeners filter and sort the All Books grid while browsing the audiobook library.

## What Changes

- Pin plugin SDK v0.4.18 and declare listener-selectable progress and sort options on All Books.
- Keep the existing home sections, including the Authors and Narrators shelves.

## Impact

- Affected spec: `audiobook-home`.
- The new declaration requires a host that supports the SDK v0.4.18 grid options.
