## Why

CORE-5054: Audiobook identifiers fall back to title searches and iTunes lookups miss the response envelope. Multi-file parsing and metadata imports can discard book evidence.

## What Changes

Resolve ISBN and ASIN to provider records, correct lookup mappings and declare editable field locks. Preserve directory evidence, credits and readable text, and reject non-regular Audiobookshelf exports.
