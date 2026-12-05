## Why

CORE-199 starts the local document-to-audiobook pipeline with a deterministic, hostile-input-safe
normalization boundary. The audiobook plugin needs a versioned representation of source text before
durable synthesis, provider selection or artifact publication can be specified without coupling
those later stages to individual document formats.

The existing audiobook decision excludes ebooks and comics as catalogue Media because Beamfall is
not a reader. This change preserves that boundary: a document is a transient generation input, not
a Library item, page-rendering surface or new Entity Kind. Only the generated audio becomes
Audiobook Media.

## What Changes

- Define a versioned structured Document representation with ordered sections and paragraphs.
- Normalize strict UTF-8 plain text and Markdown without resolving links, loading external content
  or executing embedded markup.
- Derive deterministic source and canonical-content SHA-256 digests, heading-based sections and
  stable paragraph identifiers.
- Reject binary, malformed UTF-8 and over-limit inputs before normalization and bound the resulting
  section, paragraph and character counts.
- Keep every document transient and outside the audiobook catalogue; generation, synthesis and
  publication remain later CORE-199 slices.

## Impact

- Affected spec: new `document-normalization` capability.
- No bundle, SDK, wire, storage or client contract changes.
- Adds no network, filesystem, process or model dependency.
