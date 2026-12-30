# sitrep

`sitrep` shows what needs your attention across code review services and ticket systems, in one list in the
terminal. It reads your open pull requests from GitHub and your tickets from Linear, joins a ticket to the pull
requests it links to, and sorts the rows by who has to act next.

```
REPLY    T-12    comment from alice       Rate limit the export API
FIX      app#31  CI failing, approved     Retry uploads after a timeout
MERGE    T-9     approved                 Show the plan on the billing page
REVIEW   api#7   review requested by bob  Drop the legacy token table
WAITING  T-15    waiting on review        Cache the dashboard queries
```

Today sitrep prints this list with `--plain`. An interactive view comes later.

## Install

```sh
brew install jigsmiths/tap/sitrep   # once a release exists
just install                        # from a checkout
```

A `github` connection needs the [GitHub CLI](https://cli.github.com) in `PATH`, logged in with `gh auth login`.

## Use

```sh
sitrep --plain                      # fetch once, print the list and exit
sitrep --plain --config PATH        # read another config file
sitrep --version
```

The state column has colour when the output is a terminal.

Problems go to stderr, one line for each connection, and the rows of the other connections still print:

```
!  work-linear: the key was rejected by Linear: check LINEAR_API_KEY in ~/.config/linear/env
```

The exit status is 1 only when no connection worked or the config file cannot be read, and 2 for wrong usage.

## Config

sitrep reads `$XDG_CONFIG_HOME/sitrep/config.yml`, or `~/.config/sitrep/config.yml` when that variable is not set.
Without a config file it acts as if you had one `github` connection named `github`.

```yaml
connections:
  - name: work-github
    type: github
  - name: work-linear
    type: linear
    env_file: ~/.config/linear/env
    test_statuses: [QA]
    timeout: 10s
```

Every entry is one connection. You can have several of the same type, each with its own name.

| Key | For | Meaning |
| --- | --- | --- |
| `name` | every type | The name in problem reports. It must be unique. |
| `type` | every type | `github` or `linear`. |
| `timeout` | every type | How long to wait for this connection. The default is `10s`. |
| `env_file` | `linear` | A shell env file with a line such as `LINEAR_API_KEY=...` or `export LINEAR_API_KEY="..."`. |
| `test_statuses` | `linear` | The status names that mean a ticket waits for you to test it. The default is none. |

- `github` uses the login of `gh`. sitrep never stores or reads a token.
- `linear` reads `LINEAR_API_KEY` from `env_file` when you set it, and from the environment when you do not.

A wrong entry (an unknown type, no name, a name that is already used, a key that its type does not have, an
`env_file` that cannot be read) is skipped with a problem report, and the other connections load. A config file that is not valid YAML stops sitrep
with the line number.

## States

Each row has one state, the most urgent of its reasons. The rows are sorted in this order:

| State | Meaning |
| --- | --- |
| `REPLY` | Someone waits for your answer. A reviewer has the last word in an open thread of your pull request, or the newest comment on a ticket is from someone else and you have not reacted to it. |
| `FIX` | Your pull request needs work: changes requested, CI failing or conflicts. |
| `MERGE` | Your pull request is approved. |
| `TEST` | Your ticket is in one of the `test_statuses`, or it is in progress and its pull request is merged. |
| `REVIEW` | A person asked for your review. Requests from bots are left out. |
| `WAITING` | Nothing to do yet: the pull request waits for review or CI, or the ticket is in progress. |
| `DRAFT` | Your pull request is a draft. |

What gets a row:

- A ticket assigned to you that is in progress, or that links to one of your open pull requests. The ticket and
  the pull request share one row, under the ticket's name. A ticket with two pull requests gets a row for each.
- A ticket of someone else, when Linear notified you in the last 14 days of a mention or a new comment that you
  have not read or answered.
- Each of your open pull requests that no ticket links to.
- Each open pull request where your review is requested.

## Development

```sh
just build      # build ./sitrep
just test       # run the tests with the race detector
just lint       # run golangci-lint
just check      # gofmt, lint and tests, as CI runs them
```

The code is split so that the rules know no service:

| Package | Role |
| --- | --- |
| `internal/source` | The neutral types (`Review`, `Ticket`) and the two capabilities a connection can have: `ReviewSource` and `TicketSource`. |
| `internal/connector/github`, `internal/connector/linear` | One package for each service. It fetches and translates into the neutral types. |
| `internal/connector` | Opens the configured connections and fetches from all of them at the same time. |
| `internal/attention` | The rules: from reviews and tickets to sorted rows. |
| `internal/plain` | Prints the rows as text. |
| `internal/config` | Reads the config file. |

To add a service, write a package that implements `source.ReviewSource`, `source.TicketSource` or both, and add
one line for its type name to `openers` in `internal/connector/connector.go`.

Releases follow [conventional commits](https://www.conventionalcommits.org/): after CI passes on `main`, the
release workflow tags the next version and publishes the binaries and the Homebrew cask.
