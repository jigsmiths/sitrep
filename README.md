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

`sitrep` opens this list in an interactive view with tabs, which stays open and refreshes itself.
`sitrep --plain` prints the list once.

## Install

```sh
brew install jigsmiths/tap/sitrep
just install                        # from a checkout
```

A `github` connection needs the [GitHub CLI](https://cli.github.com) in `PATH`, logged in with `gh auth login`.

## Use

```sh
sitrep                              # open the interactive view
sitrep --plain                      # fetch once, print the list and exit
sitrep --config PATH                # read another config file, with or without --plain
sitrep --version
```

### The interactive view

The view has one tab for each entry under `tabs` in the config. Each tab shows its number of rows, a `•` when
a row in it changed since the refresh before, and a `!` when it could not load. The row under the cursor has a
preview, at the side on a wide terminal and below the table on a narrow one.

| Key | Action |
| --- | --- |
| `tab`, `→` and `shift+tab`, `←` | Next and previous tab. |
| `j`, `↓` and `k`, `↑` | Move the cursor. `g` and `G` go to the first and the last row. |
| `enter` | Open what needs you in the browser: the thread or comment to answer, or else the pull request or ticket. |
| `p` | Open the row's pull request. |
| `l` | Open the row's ticket. |
| `t` | Show the unresolved review threads of the row's pull request. Those where someone else spoke last come first. |
| `d` | Show the diff of the row's pull request. |
| `M` | Enable auto-merge for the row's pull request. sitrep asks first, and only `y` enables it. |
| `s` | Snooze the row, or wake a snoozed row. |
| `S` | Show or hide the snoozed rows of an `attention` tab. |
| `/` | Filter the rows of every tab by text. `enter` keeps the filter and `esc` clears it. |
| `r` | Refresh the tab you are on. For a `reviews` tab that is one search. `attention`, `mine` and `tickets` tabs share one fetch, so they refresh together. |
| `R` | Refresh every tab. After `r` or `R` the view says how many rows changed. |
| `P` | Show or hide the preview. |
| `?` | Show every key and what it does, with the keys and commands from your config. |
| `q` | Quit. |

The bottom line names the keys too: your own commands first, then the actions with the keys they have now. On
a narrow terminal it leaves out the last entries and always ends with `? help`.

Every connection and tab refreshes together, every `refresh` of the config. The cursor stays on its row. A
row that is new, or whose state or reasons changed, has a `•` until the cursor has left it.

Threads and the diff fill the screen. `j` and `k` scroll by a line, `space` by a page, `g` and `G` go to the
start and the end, and `esc` goes back to the table. sitrep fetches them when you press the key, so they add
nothing to a refresh.

Auto-merge is the only thing sitrep changes in a service. The service merges the pull request once its own
conditions are met, with the `merge_method` of the connection.

When a connection fails, its rows from the last refresh that worked stay on screen. The bottom of the view
names the connection, the problem and the time of those rows, and the other connections keep refreshing.

#### Snooze

`s` hides a row from the `attention` tabs until later. sitrep asks until when: `1`, `2` or `3` for that many
hours, `d` until 09:00 tomorrow or `w` for 1 week. Any other key cancels.

- The row comes back at that time, or earlier when its state or reasons change, such as with a new comment.
- The other tabs keep the row, with a `z` in front of it.
- An `attention` tab shows how many rows it hides at the bottom right. `S` shows them, and `s` on one wakes it.
- A tab of the type `snoozed` lists the snoozed rows by themselves. `s` on a row there wakes it. The tab
  shows only while a row is snoozed, and when its last row wakes the view goes back to the `attention` tab.
- `sitrep --plain` leaves the snoozed rows out and prints their number to stderr.

The snoozes are in `$XDG_STATE_HOME/sitrep/snoozed.json`, or `~/.local/state/sitrep/snoozed.json` when that
variable is not set, so they last when sitrep restarts. For each row the file has its links, the time it wakes
and a hash of its state and reasons.

### The plain list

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
refresh: 5m

connections:
  - name: work-github
    type: github
  - name: work-linear
    type: linear
    env_file: ~/.config/linear/env
    test_statuses: [QA]
    timeout: 10s

tabs:
  - title: Attention
    type: attention
  - title: Mine
    type: mine
  - title: Approved
    type: reviews
    connection: work-github
    filters: is:open author:@me review:approved -is:draft
  - title: Merged 2w
    type: reviews
    connection: work-github
    filters: is:merged author:@me merged:>={{ nowModify "-2w" }}
```

`refresh` is how often the interactive view fetches by itself. The default is `5m` and the shortest is `10s`.
`r` and `R` in the view refresh at once, whatever the interval.

### Connections

Every entry is one connection. You can have several of the same type, each with its own name.

| Key | For | Meaning |
| --- | --- | --- |
| `name` | every type | The name in problem reports. It must be unique. |
| `type` | every type | `github` or `linear`. |
| `timeout` | every type | How long to wait for this connection. The default is `10s`. |
| `merge_method` | `github` | How auto-merge merges: `merge`, `squash` or `rebase`. The default is `merge`. |
| `skip_reviewed` | `github` | Set it to `true` to leave out the pull requests you reviewed. A refresh then costs about 9 points less. The default is `false`. |
| `env_file` | `linear` | A shell env file with a line such as `LINEAR_API_KEY=...` or `export LINEAR_API_KEY="..."`. |
| `test_statuses` | `linear` | The status names that mean a ticket waits for you to test it. The default is none. |

- `github` uses the login of `gh`. sitrep never stores or reads a token.
- `linear` reads `LINEAR_API_KEY` from `env_file` when you set it, and from the environment when you do not.

A wrong entry (an unknown type, no name, a name that is already used, a key that its type does not have, an
`env_file` that cannot be read) is skipped with a problem report, and the other connections load. A config file that is not valid YAML stops sitrep
with the line number.

### Tabs

Every entry under `tabs` is one tab of the interactive view, in that order. Without `tabs` the view has
`Attention`, `Mine` and `Tickets`.

| Type | Shows | Needs |
| --- | --- | --- |
| `attention` | The list of `--plain`, from every connection. | |
| `mine` | Your open pull requests, from every connection. | |
| `tickets` | Every open ticket assigned to you, from every connection. | |
| `snoozed` | The rows of `attention` that are snoozed now. The tab shows only while a row is snoozed. | |
| `reviews` | The pull requests that one connection finds for `filters`, at most 30, newest first. The tab's number is the count of all matches. | `connection` and `filters` |

`filters` is in the search syntax of the connection's service. For `github` that is the
[pull request search](https://docs.github.com/en/search-github/searching-on-github/searching-issues-and-pull-requests),
so you can paste the `filters` of a [gh-dash](https://github.com/dlvhdr/gh-dash) section.
`{{ nowModify "-2w" }}` becomes the date that far from today. Its units are `h`, `d`, `w`, `mo` and `y`, and
no other template works.

A row in a `mine` or `reviews` tab has the same state and reasons as in `Attention`. A pull request that is
not yours shows the state its author would see, and a merged or closed one shows `MERGED` or `CLOSED`.

A row in a `tickets` tab has the state and reasons of `Attention` too, with the ticket's status among the
reasons. A ticket that `Attention` leaves out, because nobody has started it and it has no pull request, shows
`TODO`.

A wrong tab keeps its place and shows its problem, and the other tabs load.

### Keys

`keys` moves an action of the view to another key, or gives a key a command of your own.

```yaml
keys:
  - key: o
    action: open_review
  - key: w
    name: worktree
    command: cd ~/src/"$SITREP_REPO" && git switch "$SITREP_BRANCH"
```

| Key | Meaning |
| --- | --- |
| `key` | The key, such as `w`, `W` or `ctrl+e`. |
| `action` | An action of the view, from the list below. |
| `command` | A shell command. An entry has an `action` or a `command`, not both. |
| `name` | What the view calls the command when it ends. The default is the command itself. |

The actions are `down`, `up`, `top`, `bottom`, `next_tab`, `previous_tab`, `refresh_tab`, `refresh_all`,
`toggle_preview`, `open`, `open_review`, `open_ticket`, `threads`, `diff`, `auto_merge`, `snooze` and
`show_snoozed`.

- An action keeps its usual key too. To free that key, give it to another entry.
- `q`, `/`, `esc`, `y`, `?` and `ctrl+c` cannot change. Neither can the keys of the threads and diff screen, or the `1`, `2`, `3`, `d` and `w` of the snooze question.
- A wrong entry is skipped and named at the bottom of the view. The other entries still work.

A command runs in your `$SHELL` with the terminal to itself, and sitrep comes back when it ends. The row under
the cursor reaches the command in these environment variables:

| Variable | Value |
| --- | --- |
| `SITREP_KEY` | The short name of the row's pull request as sitrep shows it, such as `app#12`. |
| `SITREP_REPO` | The repository of the row's pull request, such as `acme/app`. |
| `SITREP_NUMBER` | The number of the pull request. |
| `SITREP_BRANCH` | The branch of the pull request. |
| `SITREP_URL` | The link to the pull request. |
| `SITREP_TICKET_KEY` | The row's ticket, such as `T-1`. |
| `SITREP_TICKET_URL` | The link to the ticket. |

A variable is not set when the row has no such value. Quote each variable, as in `"$SITREP_BRANCH"`: the author
of a pull request chooses its branch name, and an unquoted one can split into more arguments. sitrep never puts
a value into the command's text, so a quoted variable cannot run as code.

#### Jump to a terminal tab

A command can take you to the terminal tab where you work on the row. Name each tab after its pull request or
ticket, such as `app#12 fix login`. Then a script needs two commands of your terminal multiplexer: one that
lists the tabs with their names, and one that focuses a tab.

This one is for the Rex terminal. It focuses the first tab whose name has the row's `SITREP_KEY` as a word,
or else its `SITREP_TICKET_KEY`:

```sh
#!/bin/sh
for wanted in "$SITREP_KEY" "$SITREP_TICKET_KEY"; do
  [ -n "$wanted" ] || continue
  for session in $(rex ls -q --short=false); do
    window=$(rex window ls -s "$session" --json |
      jq -r --arg wanted "$wanted" \
        'first(.windows[] | select((.label // "") | split(" ") | index($wanted)) | .window_id) // empty')
    if [ -n "$window" ]; then
      # rex focus alone does not bring another session to the front, so ask the app to show it.
      app=$(rex client ls --json | jq -r 'first(.clients[] | select(.info.kind == "app" and .principal.transport == "unix") | .client_id) // empty')
      if [ -n "$app" ]; then
        exec rex -C "$app" do session.select session_id="$session" window_id="$window" >/dev/null
      fi
      exec rex focus -s "$session" "$window"
    fi
  done
done
echo "no tab for ${SITREP_KEY:-$SITREP_TICKET_KEY}" >&2
exit 1
```

```yaml
keys:
  - key: J
    name: tab
    command: ~/.config/sitrep/jump.sh
```

For another multiplexer, replace the `rex` commands. The script has `jq` take the wanted name as an
argument, so the name never becomes part of the `jq` program.

### Alerts

Without an `alerts` section sitrep sends no desktop alerts. Each entry turns them on for one connection:

```yaml
alerts:
  - connection: work-linear
  - connection: personal-github
    states: [reply, review]
  - connection: work-github
    command: ~/bin/notify.sh
```

| Key | Value |
| --- | --- |
| `connection` | The name of a connection. Its data decides when this entry alerts. |
| `states` | Alert only for a reason in one of these [states](#states), in lower case. Without it every state alerts. |
| `show` | Who shows the alert, `system` or `terminal`. Without it the system does. |
| `command` | A shell command to run in place of an alert that sitrep shows. Not together with `show`. |

- After a refresh, a row in the `attention` tab alerts when it needs something that it did not need before,
  such as a new comment. A row that is new alerts too.
- A row that joins a ticket and a pull request alerts under the connection that the new reason comes from. A
  comment on the ticket alerts under the ticket's connection, and a failing check under the pull request's.
- The first load sends no alerts, and a snoozed row sends none. When a snoozed row comes back, it alerts.
- A connection that failed sends no alerts in the refresh where it answers again.
- More than 3 alerts from one entry in one refresh become one alert that counts the rows.
- A wrong entry is skipped and named at the bottom of the view. So is an alert that cannot be sent.

sitrep shows the alert with `osascript` on macOS and with `notify-send` on Linux. The text of the alert is an
argument of that command and never part of a script.

A click on that alert does not lead to the row. On macOS it opens Script Editor, because `osascript` sends the
alert, and on Linux it does nothing. For a click that leads back to sitrep, use `show: terminal`.

#### Alerts that the terminal shows

```yaml
alerts:
  - connection: work-linear
    show: terminal
```

With `show: terminal` sitrep writes the `OSC 9` sequence, and the terminal that sitrep runs in shows the alert.
iTerm2, Ghostty, kitty, WezTerm and Rex show it. A terminal that does not know the sequence shows nothing, so
try one alert before you rely on it.

- A click on the alert brings the terminal to the front. Rex also shows the tab that sitrep runs in.
- When sitrep's pane gets focus after such an alert, sitrep goes to the `attention` tab, clears the filter and
  puts the cursor on the alert's row. For an alert that counts several rows it only goes to the tab.
- The terminal does not say which alert you clicked. After several alerts, sitrep goes to the row of the newest.
- An alert that comes while sitrep's pane has focus does not move the cursor.
- sitrep removes control characters from the text, so a title cannot end the sequence and start another one.

A `command` runs in your `$SHELL` in the background, for 10 seconds at most. It gets the alert in these
variables, and for an alert about one row also the row's variables from [Keys](#keys):

| Variable | Value |
| --- | --- |
| `SITREP_ALERT_TITLE` | The first line of the alert, such as `REPLY app#12`. |
| `SITREP_ALERT_BODY` | The rest of the alert: the new reasons and the row's title. |
| `SITREP_STATE` | The state of the most urgent new reason, such as `REPLY`. Only for one row. |
| `SITREP_REASON` | The new reasons. Only for one row. |
| `SITREP_TITLE` | The row's title. Only for one row. |

Quote the variables in the command, as for a key's command.

### GitHub's request limit

GitHub allows 5,000 points of GraphQL requests an hour. A refresh costs about 20 points for the lists, and 1 or 2
more for all `reviews` tabs together. The default `refresh` of `5m` uses about 260 points an hour, and a
`refresh` of `30s` about 2,640. Other tools that use `gh` share the same limit.

About 9 of the 20 points pay for the pull requests you reviewed. `skip_reviewed: true` on the connection
leaves them out.

## States

Each row has one state, the most urgent of its reasons. The rows are sorted in this order:

| State | Meaning |
| --- | --- |
| `REPLY` | Someone waits for your answer. A reviewer has the last word in an open thread of your pull request, someone else has the last word in an open thread that you started on a pull request you reviewed, or the newest comment on a ticket is from someone else and you have not reacted to it. |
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
- Each open pull request of someone else that you reviewed, when someone answered a thread you started. sitrep
  reads the 20 that changed last, and the first 20 threads of each.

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
| `internal/source` | The neutral types (`Review`, `Ticket`) and the capabilities a connection can have: `ReviewSource`, `ReviewSearcher`, `ThreadReader`, `Differ`, `AutoMerger` and `TicketSource`. |
| `internal/connector/github`, `internal/connector/linear` | One package for each service. It fetches and translates into the neutral types. |
| `internal/connector` | Opens the configured connections and fetches from all of them at the same time. |
| `internal/attention` | The rules: from reviews and tickets to sorted rows. |
| `internal/plain` | Prints the rows as text. |
| `internal/snooze` | Keeps the snoozed rows in the state file. |
| `internal/alert` | Decides which changes get a desktop alert, and builds the alert. |
| `internal/board` | Fetches once for the interactive view and sorts the result into the configured tabs. |
| `internal/tui` | The interactive view. |
| `internal/config` | Reads the config file. |

To add a service, write a package that implements `source.ReviewSource`, `source.TicketSource` or both, and add
one line for its type name to `openers` in `internal/connector/connector.go`. A service whose connection also
implements `source.ReviewSearcher` can fill `reviews` tabs. `source.ThreadReader`, `source.Differ` and
`source.AutoMerger` are what the `t`, `d` and `M` keys need. A key whose capability the connection lacks says so.

Releases follow [conventional commits](https://www.conventionalcommits.org/): after CI passes on `main`, the
release workflow tags the next version and publishes the binaries and the Homebrew cask.
