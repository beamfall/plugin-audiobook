## 1. Structured document contract

- [x] 1.1 Specify the transient-input boundary, versioned Document shape and deterministic hashes.
- [ ] 1.2 Implement Document, Section and Paragraph values with canonical content hashing.

## 2. Safe native normalization

- [ ] 2.1 Implement bounded strict UTF-8 plain-text normalization.
- [ ] 2.2 Implement bounded Markdown normalization with heading-derived sections and no external resolution.
- [ ] 2.3 Add unit, adversarial and fuzz coverage for determinism, limits and hostile inputs.

## 3. Validation

- [ ] 3.1 Run focused document normalization tests and static formatting checks.
- [ ] 3.2 Run the repository gate when the shared compile lane is available.
