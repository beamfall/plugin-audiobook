# audiobook-home Specification

## Purpose

What the audiobook home layout declares for browsing people: the credit roles the bundle
names and the shelves that list People by role.

## Requirements

### Requirement: Person credit roles and shelves

The audiobook bundle SHALL declare `author`, `narrator` and `translator` credit
roles with English and French labels. The home layout SHALL declare Authors
and Narrators shelves that request People credited in their respective roles.

#### Scenario: Browse people by credit role

- **WHEN** a host resolves the Authors and Narrators shelf sources
- **THEN** Authors requests `author` credits and Narrators requests `narrator` credits
- **AND** the bundle provides English and French labels for both shelves and all three roles

### Requirement: Genres shelf

The audiobook home layout SHALL declare a Genres shelf that lists the library's
genre entities through the `entity-items` source.

#### Scenario: Browse audiobook genres

- **WHEN** a client renders the audiobook home layout for a library with genres
- **THEN** the layout offers a shelf named "Genres" in English and French
- **AND** the shelf requests entities of kind `genre`
