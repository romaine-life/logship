# logship

What home-sync and [log-ship](https://forgejo.romaine.life/romaine-life/log-ship) share about the
pile of app logs on the NAS ([AHT-25](https://openproject.home.romaine.life/wp/AHT-25)): log-ship's
`Config`, which home-sync writes (`~\.home-sync\log-ship-config.json`), and the logs apps declare in
at-update's records (`registered`). The shipping itself (log-ship's place in each file, the folder
watches, the status) is log-ship's own.

It was at-home-tools' `logship` package until shared packages got repositories of their own
([AGT-85](https://openproject.home.romaine.life/wp/AGT-85),
[AHT-258](https://openproject.home.romaine.life/wp/AHT-258)), then a Go package with this Rust crate
beside it until log-ship, its last Go user, became Rust
([LOGSHIP-2](https://openproject.home.romaine.life/wp/LOGSHIP-2)); the Go's Shipper, watcher, `Merge`
and `LongPath` moved into log-ship. Its Go releases (up to v0.1.10) keep their tags.

## Using it

```toml
logship = { git = "https://forgejo.romaine.life/romaine-life/logship", tag = "<the latest release tag>" }
```

- `Source`, `Config` (`sources: None` is Go's nil, written `null`), written as Go's JSON wrote
  them (gojson).
- `registered`, `expand` (Windows): the logs at-update's records declare, each `%VAR%` expanded.

## Testing

`cargo test`.

## Shipping

A library: the `release-module` topic in
[pipeline-templates](https://forgejo.romaine.life/romaine-life/pipeline-templates)' `fleet.json`
tags each merge that changes the code, and programs take it by that git tag.
