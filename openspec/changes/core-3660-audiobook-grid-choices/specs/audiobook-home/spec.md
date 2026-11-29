## ADDED Requirements

### Requirement: Listener-selectable All Books filters and sorts

The All Books home grid SHALL declare `any`, `not-started`, `in-progress` and
`finished` progress options in that order and SHALL default to `any`. It SHALL
declare title, author, narrator, recently added and recently played sorts in
that order and SHALL default to title. Author and narrator sorting SHALL use
`person-relation` with the corresponding credit role. The grid SHALL leave
its fixed progress filter, sort key and sort credit role unset.

#### Scenario: Discover the All Books browse controls

- **WHEN** a host reads the All Books section declaration
- **THEN** it receives the progress and sort choices and their defaults on that grid
- **AND** the Authors and Narrators sections remain shelves
