# player-spec Specification

## Purpose

The Player Specs this plugin declares, which tell core and the clients how the player presents its Media (ADR-0246).

## Requirements

### Requirement: The bundle declares its Player Spec

This plugin SHALL declare a Player Spec (`book`) with `schemaVersion` 1 and an explicit `requiredCapabilities`: the `audio-long-form` host preset, with the sleep timer able to stop at the end of the chapter and next/previous moving by chapter. Both match the preset today; the spec states them so a preset change cannot take them from books. The specs SHALL pass the plugin-sdk validator with no diagnostics.

#### Scenario: Sleep at the end of a chapter

- **WHEN** a client resolves the Player Spec for a book
- **THEN** the sleep timer offers end of chapter

#### Scenario: Skip a chapter from a headset

- **WHEN** a listener presses next on a headset or media key
- **THEN** the player moves to the next chapter

### Requirement: The book spec carries the book transport

The `book` Player Spec SHALL declare the transport a book plays with, so clients render it from the spec instead of branching on the media kind: `transport.primary` previous chapter, skip back, play/pause, skip forward and next chapter, with 30-second skips both ways.

#### Scenario: Book transport

- **WHEN** a client renders the primary transport for a book
- **THEN** it shows previous chapter, back 30 seconds, play/pause, forward 30 seconds and next chapter, in that order
