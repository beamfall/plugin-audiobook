## ADDED Requirements

### Requirement: Resolve provider records
The plugin SHALL resolve ISBN and ASIN hints through identifier-specific queries and map the resulting provider record with the same metadata paths as a selected search result.

#### Scenario: Open Library resolves a book
- **WHEN** an ISBN or Amazon identifier matches a work
- **THEN** the work key drives the ordinary work lookup

#### Scenario: Apple returns an envelope
- **WHEN** iTunes returns a lookup document
- **THEN** the first result supplies fields, artwork and entities

### Requirement: Preserve book evidence
The plugin SHALL retain directory year and identifier evidence, protect explicit author credits and editable fields, preserve description and prose boundaries, and restrict Audiobookshelf exports to regular files.

#### Scenario: A multi-part book has folder identifiers
- **WHEN** embedded tags omit the identifiers
- **THEN** the parts retain the folder hints

#### Scenario: An export is a directory
- **WHEN** the importer opens the export
- **THEN** it rejects the input before decoding
