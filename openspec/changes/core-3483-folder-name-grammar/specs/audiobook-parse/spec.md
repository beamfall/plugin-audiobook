## ADDED Requirements

### Requirement: Book folder names are read with the folder grammar

The parser SHALL read a book folder's name with Audiobookshelf's folder grammar, removing format
noise and abridgement from the title and taking out the author, series, series position, year,
ASIN, ISBN, narrators and subtitle. Folder-derived values SHALL rank below embedded tags.

#### Scenario: Author left in an untagged title

- **WHEN** an untagged book sits in `Amy Poehler - Yes Please/` or `Rich Dad Poor Dad... - Robert T. Kiyosaki/`
- **THEN** the title is `Yes Please` or `Rich Dad Poor Dad...` and the author credit names the other segment

#### Scenario: Series, identifiers and noise in brackets

- **WHEN** the folder is `Empire of Storms [Throne of Glass 5]`, `Atomic Habits [B07RFSSYBH]` or `The Road [V0] (What.cd)`
- **THEN** the series is `Throne of Glass` at position 5, the ASIN is a search hint, and no bracket text stays in the title

#### Scenario: Tags win

- **WHEN** a file carries an author, narrator, date or ASIN tag
- **THEN** the tag value is used and the folder value is ignored
