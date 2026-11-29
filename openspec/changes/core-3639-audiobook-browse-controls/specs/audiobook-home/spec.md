## ADDED Requirements

### Requirement: Person credit roles and shelves

The audiobook bundle SHALL declare `author`, `narrator` and `translator` credit
roles with English and French labels. The home layout SHALL declare Authors
and Narrators shelves that request People credited in their respective roles.

#### Scenario: Browse people by credit role

- **WHEN** a host resolves the Authors and Narrators shelf sources
- **THEN** Authors requests `author` credits and Narrators requests `narrator` credits
- **AND** the bundle provides English and French labels for both shelves and all three roles

### Requirement: Book grid progress and sort views

The audiobook home layout SHALL declare book grids for not started, in progress,
and finished states, and book grids sorted by author credit, ordered container
position, recently added, and recently played. Each view SHALL source all book
items before applying its declared filter or sort, and have an English and
French title. The default All Books grid SHALL remain available.

#### Scenario: Browse books by progress or sort order

- **WHEN** a host resolves the audiobook home book grids
- **THEN** each progress grid requests its designated playback state
- **AND** the sort grids use the author credit, series child position, date added, and last played respectively
- **AND** the default All Books grid retains the source's default order and all playback states
