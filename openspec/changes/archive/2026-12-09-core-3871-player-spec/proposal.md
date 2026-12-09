# Player Spec

CORE-3871 (ADR-0246): plugin-sdk v0.7.0 adds `Bundle.PlayerSpecs`, so a plugin declares how the player presents its Media instead of each client hardcoding it. Declare one `book` spec: the `audio-long-form` host preset, with the sleep timer able to stop at the end of the chapter and next/previous moving by chapter. Both match the preset today; the spec states them so a preset change cannot take them from books. Every spec has `schemaVersion` 1 and an explicit `requiredCapabilities`.

Non-goals: change kinds, layouts, scrapers or parsing; set an items label (the items tab takes its title from the child kind's display label). Evidence: package tests (including `RunBundleConformance` and a test pinning the spec IDs with zero validator diagnostics), gofmt, lint and strict specs against plugin-sdk v0.7.0. Rollback: remove the specs; core falls back to the host preset for the media class.
