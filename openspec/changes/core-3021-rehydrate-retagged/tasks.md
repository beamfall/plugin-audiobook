## 1. Plugin

- [x] 1.1 Declare `audiobook-hydrated-fingerprint` and add `DecideHydrationWrite`
- [x] 1.2 Add tests for the decision table and the declared field
- [ ] 1.3 Run `script/gate.sh` at release

## 2. Core

- [ ] 2.1 After the plugin release and repin, implement `HydrationRehydrator` on the audiobook
  hydration mapper, keeping rows another writer owns on replace (§9.7)
