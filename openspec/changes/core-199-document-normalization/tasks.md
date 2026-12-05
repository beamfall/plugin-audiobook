## 1. Structured document contract

- [x] 1.1 Specify the transient-input boundary, versioned Document shape and deterministic hashes.
- [x] 1.2 Implement Document, Section and Paragraph values with canonical content hashing.
- [ ] 1.3 Amend ADR-0055 in a clean `core-private` worktree to permit transient document inputs while
  keeping ebook reader/catalogue behavior out of scope (separate CORE-199 dependency; the plugin
  repository does not own that ADR).

## 2. Safe native normalization

- [x] 2.1 Implement bounded strict UTF-8 plain-text normalization.
- [x] 2.2 Implement bounded Markdown normalization with heading-derived sections and no external resolution.
- [x] 2.3 Add unit, adversarial and fuzz coverage for determinism, limits and hostile inputs.

## 3. Validation

- [x] 3.1 Run focused document normalization tests and static formatting checks.
- [ ] 3.2 Run the repository gate when the shared compile lane is available.
