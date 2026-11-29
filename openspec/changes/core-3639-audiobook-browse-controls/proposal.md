# Audiobook browse roles and grid views

Ticket CORE-3639.

## Why

The Authors shelf currently lists all People. Listeners also need a dedicated
Narrators shelf and book views by listening progress, author, series order,
and recency.

## What Changes

Use the [plugin SDK browse declarations](https://github.com/beamfall/plugin-sdk/tree/v0.4.17)
for localized credit roles, role-filtered person shelves, and book grids with
individual progress filters or sort keys. Keep the default All Books grid and
the Genres shelf.
