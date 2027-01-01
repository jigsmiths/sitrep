# Development

```sh
just build      # build ./sitrep
just test       # run the tests with the race detector
just lint       # run golangci-lint
just check      # gofmt, lint and tests, as CI runs them
```

The rules in `internal/attention` know no service. Each service has one package under `internal/connector`,
which fetches and translates into the neutral types of `internal/source`.

To add a service, write a package that implements `source.ReviewSource`, `source.TicketSource` or both, and add
one line for its type name to `openers` in `internal/connector/connector.go`. A service whose connection also
implements `source.ReviewSearcher` can fill `reviews` tabs. `source.ThreadReader`, `source.Differ` and
`source.AutoMerger` are what the `t`, `d` and `M` keys need. A key whose capability the connection lacks says so.

Releases follow [conventional commits](https://www.conventionalcommits.org/): after CI passes on `main`, the
release workflow tags the next version and publishes the binaries and the Homebrew cask.
