## ADDED Requirements

### Requirement: The book spec carries the book transport

The `book` Player Spec SHALL declare the transport a book plays with, so clients render it from the spec instead of branching on the media kind: `transport.primary` previous chapter, skip back, play/pause, skip forward and next chapter, with 30-second skips both ways.

#### Scenario: Book transport

- **WHEN** a client renders the primary transport for a book
- **THEN** it shows previous chapter, back 30 seconds, play/pause, forward 30 seconds and next chapter, in that order
