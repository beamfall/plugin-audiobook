# Audiobook Genres shelf

Ticket CORE-3639.

## Why

The audiobook plugin declares and hydrates genre entities, but listeners have
no entry point to browse them on the audiobook home layout.

## What Changes

Add a localized Genres shelf to the home layout using the existing `entity-items`
source for the `genre` entity kind.
