# sitrep

[![ci](https://github.com/jigsmiths/sitrep/actions/workflows/ci.yml/badge.svg)](https://github.com/jigsmiths/sitrep/actions/workflows/ci.yml)

sitrep shows what needs your attention across GitHub and Linear, in one list in the terminal. It joins a
ticket to its pull requests and sorts the rows by who has to act next.

```
REPLY    T-12    comment from alice       Rate limit the export API
FIX      app#31  CI failing, approved     Retry uploads after a timeout
MERGE    T-9     approved                 Show the plan on the billing page
REVIEW   api#7   review requested by bob  Drop the legacy token table
WAITING  T-15    waiting on review        Cache the dashboard queries
```

- An interactive view with tabs that refreshes itself, and `--plain` to print the list once.
- Tabs for the attention list, your pull requests, your tickets and any pull request search.
- Threads, the diff and auto-merge of a pull request from the row.
- Snooze a row until later. It comes back early when it changes.
- Desktop or terminal alerts for each connection.
- Your own keys and shell commands, with the row in environment variables.
- A connection that fails keeps its last rows, and the other connections keep refreshing.

## Install

```sh
brew install jigsmiths/tap/sitrep
```

A `github` connection needs the [GitHub CLI](https://cli.github.com) in `PATH`, logged in with `gh auth login`.
sitrep never stores a token.

## Use

```sh
sitrep                # open the interactive view
sitrep --plain        # fetch once, print the list and exit
sitrep --config PATH  # read another config file
```

Press `?` in the view to see every key.

Without a config file sitrep uses one `github` connection. To add Linear, put this in
`~/.config/sitrep/config.yml`:

```yaml
connections:
  - name: github
    type: github
  - name: linear
    type: linear
    env_file: ~/.config/linear/env  # has LINEAR_API_KEY=...
```

## Reference

- [Config](docs/config.md): connections, tabs and GitHub's request limit.
- [The view and the states](docs/view.md): the keys, snooze, the plain list and what each state means.
- [Keys and commands](docs/keys.md): other keys, your own commands and a jump to a terminal tab.
- [Alerts](docs/alerts.md): when sitrep alerts and who shows the alert.

## Build from source

You need Go and [just](https://github.com/casey/just).

```sh
just check    # what CI runs: format, lint, tests
just install  # install from the checkout
```

See [docs/development.md](docs/development.md) to add a service.

## License

MIT.
