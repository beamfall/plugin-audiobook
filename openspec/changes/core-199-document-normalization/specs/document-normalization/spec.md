## ADDED Requirements

### Requirement: Documents are transient generation inputs

The audiobook plugin SHALL treat an accepted text document as a transient input to audiobook
generation, not as Media, an Entity, a Library item or a reader surface. Only a later validated
audio artifact may enter an audiobook Library. Normalization SHALL perform no network request,
external-content resolution, script execution or filesystem mutation.

#### Scenario: Markdown contains an external link

- **WHEN** Markdown text contains a link or image with a remote destination
- **THEN** normalization may retain its human-readable label
- **AND** it does not fetch or otherwise resolve the destination

### Requirement: The structured Document representation is versioned and ordered

Normalization SHALL produce a Document carrying its schema version, input format, exact-source
SHA-256, canonical-content SHA-256, title, and ordered Sections. Each Section SHALL carry a stable
identifier, heading, heading level and ordered Paragraphs. Each Paragraph SHALL carry a stable
identifier and normalized text. Markdown headings SHALL begin sections; content before the first
heading SHALL remain in an introductory section.

#### Scenario: Heading order becomes section order

- **WHEN** Markdown contains an introduction followed by level-one and level-two headings
- **THEN** the Document contains the introduction and heading-derived Sections in source order
- **AND** each heading retains its level

### Requirement: Hashes and identifiers are deterministic

The source digest SHALL be SHA-256 over the exact admitted bytes. Semantic text SHALL be normalized
to Unicode NFC before the content digest is derived. The content digest SHALL be SHA-256 over a
documented canonical encoding of normalized semantic content and SHALL exclude the source digest.
Section and Paragraph identifiers SHALL be stable for the same normalized Document and SHALL
distinguish identical text at different source positions.

#### Scenario: Equivalent run is repeated

- **WHEN** the same bytes are normalized twice with the same format and limits
- **THEN** both Documents have identical source digest, content digest, ordering and identifiers

#### Scenario: Source bytes change without changing accepted text

- **WHEN** two accepted sources differ in their exact bytes
- **THEN** their source digests differ
- **AND** their content digests may match only when their normalized semantic content matches

### Requirement: Text admission fails closed and remains bounded

Plain text and Markdown input SHALL be valid UTF-8 after an optional UTF-8 BOM, SHALL contain no
NUL byte, disallowed binary control, bidi override/isolate or unsafe default-ignorable format
character, and SHALL fit the configured positive byte, character, section and paragraph limits.
A limit or validation failure SHALL produce no partial Document.

#### Scenario: Binary is disguised as text

- **WHEN** an input named as text contains a NUL byte, invalid UTF-8 or a disallowed binary control
- **THEN** normalization rejects it without returning a partial Document

#### Scenario: Normalized content exceeds a limit

- **WHEN** input would exceed a byte, character, section or paragraph limit
- **THEN** normalization rejects the whole input deterministically

### Requirement: Title and hard ceilings are enforced independently of caller limits

A title SHALL also fit its own fixed small byte and character ceilings independent of source input
limits. The implementation SHALL also enforce fixed hard ceilings that callers cannot raise and
SHALL revalidate every normalized title, heading and paragraph after markup/entity decoding.

#### Scenario: Entity decoding grows a paragraph past the ceiling

- **WHEN** a paragraph fits the input limits but exceeds a hard ceiling after entity decoding
- **THEN** normalization rejects the whole input without returning a partial Document

### Requirement: Markdown active and external content is inert

Markdown normalization SHALL recognize headings and human-readable block text without executing
or rendering raw HTML, scripts or embedded objects. Link and image destinations, reference
destinations and autolink targets SHALL NOT become normalized spoken text. No destination may
cause I/O.

#### Scenario: Active markup is embedded

- **WHEN** Markdown contains raw HTML, a script element, an embedded object or a remote image
- **THEN** no active content is executed or resolved
- **AND** destination addresses are absent from normalized paragraphs
