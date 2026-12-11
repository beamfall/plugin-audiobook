## ADDED Requirements

### Requirement: Audiobookshelf sidecars beat embedded tags

The plugin SHALL read `metadata.json`, an OPF, `desc.txt` and `reader.txt` from a book's folder
and take each value from the first source that has it, in that order. The parse SHALL be applied
at the locked local tier so its values beat embedded tags.

#### Scenario: metadata.json and OPF beat tags

- **WHEN** a book folder holds `metadata.json` naming the title and authors and an OPF naming a narrator
- **THEN** the title and author credits come from `metadata.json` and the narrator from the OPF

#### Scenario: desc.txt fills the description

- **WHEN** a book folder holds only `desc.txt` and `reader.txt`
- **THEN** the description is the text of `desc.txt` and the narrator field and credits come from `reader.txt`

#### Scenario: Unreadable sidecar

- **WHEN** `metadata.json` cannot be parsed
- **THEN** the parse is unreadable and nothing is written or released
