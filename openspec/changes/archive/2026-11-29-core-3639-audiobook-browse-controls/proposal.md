# Audiobook browse roles

Ticket CORE-3639.

## Why

The Authors grid currently lists all People. Listeners also need a dedicated
Narrators shelf.

## What Changes

Use the [plugin SDK browse declarations](https://github.com/beamfall/plugin-sdk/tree/v0.4.17)
for localized credit roles and role-filtered person shelves. Keep the default
All Books grid and the Genres shelf. Progress filters and sort order for books
belong to view-time controls on the one All Books grid, tracked separately,
rather than seven stacked grids on the home page.
