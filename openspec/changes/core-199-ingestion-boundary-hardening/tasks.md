## 1. Import file boundary

- [x] Specify regular-file, single-descriptor and no-temp-artifact requirements.
- [ ] Reject symlinks/special files and reuse one descriptor across every JSON pass.
- [ ] Route compatibility collection through the bounded streaming importer.

## 2. Hostile JSON and identity

- [ ] Replace recursive unknown-value skipping with bounded cancellable iteration.
- [ ] Enforce record, nesting, identifier and path ceilings.
- [ ] Reject traversal paths and conflicting external-id mappings before emission.

## 3. Evidence

- [ ] Add adversarial file, JSON, cancellation, isolation and quota tests.
- [ ] Add a large-export streaming allocation benchmark.
- [ ] Run focused tests, race, fuzz smoke and the repository gate.
