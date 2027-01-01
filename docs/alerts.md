# Alerts

Without an `alerts` section in the [config](config.md) sitrep sends no desktop alerts. Each entry turns them on
for one connection:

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
| `states` | Alert only for a reason in one of these [states](view.md#states), in lower case. Without it every state alerts. |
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

## Alerts that the terminal shows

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

## Alerts that run a command

A `command` runs in your `$SHELL` in the background, for 10 seconds at most. It gets the alert in these
variables, and for an alert about one row also the row's variables from [keys.md](keys.md):

| Variable | Value |
| --- | --- |
| `SITREP_ALERT_TITLE` | The first line of the alert, such as `REPLY app#12`. |
| `SITREP_ALERT_BODY` | The rest of the alert: the new reasons and the row's title. |
| `SITREP_STATE` | The state of the most urgent new reason, such as `REPLY`. Only for one row. |
| `SITREP_REASON` | The new reasons. Only for one row. |
| `SITREP_TITLE` | The row's title. Only for one row. |

Quote the variables in the command, as for a key's command.
