## ADDED Requirements

### Requirement: Re-tagged books re-hydrate

The bundle SHALL declare the text Media field `audiobook-hydrated-fingerprint`, where Core records
the hydration key. `DecideHydrationWrite(recorded, current)` SHALL return Fresh when nothing is
recorded, Skip when the keys match or no current key exists, and Replace when they differ.

#### Scenario: Changed tag re-hydrates

- **WHEN** a hydrated book's tags change, so the current key differs from the recorded one
- **THEN** the decision is Replace and the tag-derived credits, series and genres are rewritten

#### Scenario: Unchanged file skips

- **WHEN** the current key matches the recorded one
- **THEN** the decision is Skip and nothing is written

#### Scenario: Operator locks still win

- **WHEN** a replace runs on a book whose credit an operator locked or removed
- **THEN** the locked credit stays and the removed one is not restored
