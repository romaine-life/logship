# logship

Copies the home apps' log files to the pile on the NAS as they grow
([AHT-25](https://openproject.home.romaine.life/wp/AHT-25)). A PC keeps writing its own files, so an
outage costs nothing: log-ship keeps its place in each file and picks up from there, and
session-index indexes the pile. home-sync writes log-ship's `Config` and reads the logs apps declare
(`Registered`).

It was at-home-tools' `logship` package until shared packages got repositories of their own
([AGT-85](https://openproject.home.romaine.life/wp/AGT-85),
[AHT-258](https://openproject.home.romaine.life/wp/AHT-258)).

## Using it

```text
require forgejo.romaine.life/romaine-life/logship v0.1.0
```

```go
import "forgejo.romaine.life/romaine-life/logship"
```

The Rust crate in `rust/` is the Go package's conversion
([ATT-93](https://openproject.home.romaine.life/wp/ATT-93),
[ATT-52](https://openproject.home.romaine.life/wp/ATT-52)), landing a part at a time; the Go
stays until its users have moved. Taken by tag:

```toml
logship = { git = "https://forgejo.romaine.life/romaine-life/logship", tag = "<the latest release tag>" }
```

| Go | Rust |
| --- | --- |
| `Source`, `Config` | `Source`, `Config` (`sources: None` is Go's nil, written `null`); written as Go's JSON writes them (gojson) |
| `Registered`, `Expand` | `registered`, `expand` (Windows) |
| `Merge`, `LongPath`, `Status`, `Shipper`, the watcher | not yet |

## Testing

`go test ./...`; the source and watch tests are Windows-only and use temporary folders.

`cargo test` runs the Rust's tests. `rust/src/compare.rs` checks the crate against the Go:
`CMP_DIR=<folder> go test -run '^TestCompare$' .` (compare_windows_test.go) records the Go's
answers there, and `CMP_DIR=<folder> cargo test compare` replays them: 600 configs written as
home-sync writes them, 501 folders of generated at-update records read by `Registered`, and 310
expansions, 1,411 cases, 0 different (2026-12-05, Windows; `Registered` and `Expand` are
Windows-only).

## Shipping

A library: the `release-module` topic in
[pipeline-templates](https://forgejo.romaine.life/romaine-life/pipeline-templates)' `fleet.json`
tags each merge that changes the code, and every fleet repository whose `go.mod` requires it
gets a take-up. Forgejo pushes it to its public GitHub copy, which `proxy.golang.org` serves to
builds outside CI.
