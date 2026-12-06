## 1. Import file boundary

- [x] Specify regular-file, single-descriptor and no-temp-artifact requirements.
- [x] Reject symlinks/special files and reuse one descriptor across every JSON pass.
- [x] Route compatibility collection through the bounded streaming importer.

## 2. Hostile JSON and identity

- [x] Replace recursive unknown-value skipping with bounded cancellable iteration.
- [x] Enforce record, nesting, identifier and path ceilings.
- [x] Reject traversal paths and conflicting external-id mappings before emission.

## 3. Evidence

- [x] Add adversarial file, JSON, cancellation, isolation and quota tests.
- [x] Add a large-export streaming allocation benchmark.
- [x] Run focused tests, race, fuzz smoke and the repository gate.
