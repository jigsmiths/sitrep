# The view and the states

## The interactive view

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

To move an action to another key or add a command of your own, see [keys.md](keys.md).

## Snooze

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

## The plain list

`sitrep --plain` fetches once, prints the list and exits. The state column has colour when the output is a
terminal.

Problems go to stderr, one line for each connection, and the rows of the other connections still print:

```
!  work-linear: the key was rejected by Linear: check LINEAR_API_KEY in ~/.config/linear/env
```

The exit status is 1 only when no connection worked or the config file cannot be read, and 2 for wrong usage.

## States

Each row has one state, the most urgent of its reasons. The rows are sorted in this order:

| State | Meaning |
| --- | --- |
| `REPLY` | Someone waits for your answer. A reviewer has the last word in an open thread of your pull request, someone else has the last word in an open thread that you started on a pull request you reviewed, someone mentioned you on a pull request, or the newest comment on a ticket is from someone else and you have not reacted to it. |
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
- Each pull request where someone mentioned you by name in the last 14 days and you have not read the GitHub
  notification. A pull request that already has a row gets the reason `mentioned` instead of a second row.
  Opening the pull request in the browser marks the notification as read, so the reason goes at the next refresh.
  sitrep reads the 200 unread notifications that changed last.
