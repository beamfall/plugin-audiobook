## ADDED Requirements

### Requirement: Export-file admission is snapshot-bound and fail-closed

The Audiobookshelf importer SHALL open one regular, non-symlink export file and SHALL reuse that
open descriptor for all inspection and emission passes. It SHALL reject special files, symlinks,
files larger than 64 MiB and a file identity that changes between admission and open. It SHALL NOT
create a temporary copy or leave an import artifact behind.

#### Scenario: Selected export is a symlink

- **WHEN** the selected export path is a symbolic link to an otherwise valid JSON file
- **THEN** the import is rejected before any item is emitted

### Requirement: JSON work and retained state are bounded

The importer SHALL reject JSON nested deeper than 128 containers, more than 250,000 item mappings
or progress rows, identifiers longer than 4 KiB, and paths longer than 16 KiB. Cancellation SHALL
be observed while inspecting, skipping unknown JSON and emitting rows. The compatibility Items API
SHALL collect the same bounded streaming path rather than use a separate unbounded object decode.

#### Scenario: Unknown field contains a nesting bomb

- **WHEN** an otherwise valid export contains more than 128 nested arrays or objects
- **THEN** the import fails with a limit error without recursion or partial emission

### Requirement: Imported path identity is unambiguous

Imported identifiers and paths SHALL be valid control-free strings within their fixed limits.
Paths SHALL NOT contain a parent-traversal segment using slash or backslash separators. Repeated
item identifiers MAY repeat the identical path but SHALL be rejected when they name different
paths. One migration run remains bound by Core to one target Profile and Library filter.

#### Scenario: Two libraries reuse one item id for different paths

- **WHEN** an export maps one item id to two different paths
- **THEN** the importer rejects the export before emitting progress

### Requirement: Unsupported active formats stay absent

The plugin SHALL NOT decompress archives, parse PDF or XML, execute a command, fetch a document
URL, or persist transient normalized document input. Plain text and Markdown normalization remain
the only accepted document formats and continue to enforce their existing hard ceilings.

#### Scenario: Caller labels PDF bytes as a document format

- **WHEN** document normalization is requested with PDF, XML or archive format
- **THEN** it returns the unsupported-format error without inspecting or executing the payload
