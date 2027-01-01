# Keys and commands

`keys` in the [config](config.md) moves an action of the view to another key, or gives a key a command of your
own.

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

## Jump to a terminal tab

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
