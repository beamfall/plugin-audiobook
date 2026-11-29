## ADDED Requirements

### Requirement: Genres shelf

The audiobook home layout SHALL declare a Genres shelf that lists the library's
genre entities through the `entity-items` source.

#### Scenario: Browse audiobook genres

- **WHEN** a client renders the audiobook home layout for a library with genres
- **THEN** the layout offers a shelf named "Genres" in English and French
- **AND** the shelf requests entities of kind `genre`
