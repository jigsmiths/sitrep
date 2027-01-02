# Config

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

The `keys` section is in [keys.md](keys.md) and the `alerts` section in [alerts.md](alerts.md).

## Connections

Every entry is one connection. You can have several of the same type, each with its own name.

| Key | For | Meaning |
| --- | --- | --- |
| `name` | every type | The name in problem reports. It must be unique. |
| `type` | every type | `github` or `linear`. |
| `timeout` | every type | How long to wait for this connection. The default is `10s`. |
| `merge_method` | `github` | How auto-merge merges: `merge`, `squash` or `rebase`. The default is `merge`. |
| `skip_reviewed` | `github` | Set it to `true` to leave out the pull requests you reviewed. A refresh then costs about 9 points less. The default is `false`. |
| `skip_mentions` | `github` | Set it to `true` to leave out the pull requests that mention you. sitrep then does not read your GitHub notifications. The default is `false`. |
| `env_file` | `linear` | A shell env file with a line such as `LINEAR_API_KEY=...` or `export LINEAR_API_KEY="..."`. |
| `test_statuses` | `linear` | The status names that mean a ticket waits for you to test it. The default is none. |

- `github` uses the login of `gh`. sitrep never stores or reads a token.
- `linear` reads `LINEAR_API_KEY` from `env_file` when you set it, and from the environment when you do not.

A wrong entry (an unknown type, no name, a name that is already used, a key that its type does not have, an
`env_file` that cannot be read) is skipped with a problem report, and the other connections load. A config file that is not valid YAML stops sitrep
with the line number.

## Tabs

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

## GitHub's request limit

GitHub allows 5,000 points of GraphQL requests an hour. A refresh costs about 20 points for the lists, and 1 or 2
more for all `reviews` tabs together. The default `refresh` of `5m` uses about 260 points an hour, and a
`refresh` of `30s` about 2,640. Other tools that use `gh` share the same limit.

About 9 of the 20 points pay for the pull requests you reviewed. `skip_reviewed: true` on the connection
leaves them out.

The mentions come from your notifications, which is a REST request and costs no GraphQL points. A `gh` login
that cannot read notifications makes the connection report a problem. `gh auth refresh -s notifications`
gives the login that right, and `skip_mentions: true` leaves the mentions out.
