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

## Testing

`go test ./...`; the source and watch tests are Windows-only and use temporary folders.

## Shipping

A library: the `release-module` topic in
[pipeline-templates](https://forgejo.romaine.life/romaine-life/pipeline-templates)' `fleet.json`
tags each merge that changes the code, and every fleet repository whose `go.mod` requires it
gets a take-up. Forgejo pushes it to its public GitHub copy, which `proxy.golang.org` serves to
builds outside CI.
