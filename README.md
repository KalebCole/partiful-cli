![Banner](https://ghrb.waren.build/banner?header=partiful-cli+%F0%9F%8E%89&subheader=Manage+Partiful+events+from+your+terminal&bg=0d1117&color=f0f6fc&support=false)

# partiful-cli

`partiful-cli` is an agentic command line tool for creating Partiful events and checking RSVPs. You can also list events, invite guests, manage cohosts, and send text blasts from your terminal. Every command prints JSON, so it works the same for people and for AI agents.

## Install

Download the archive for your platform from [GitHub Releases](https://github.com/KalebCole/partiful-cli/releases), extract it, and put the `partiful` program on your `PATH`. Builds are published for macOS, Linux, and Windows, on amd64 and arm64.

Or install with Go 1.22 or later:

```bash
go install github.com/KalebCole/partiful-cli/cmd/partiful@latest
```

Check that it works:

```bash
partiful --version
partiful doctor
```

## Log in

```bash
partiful auth login
```

The CLI asks for your phone number and then the code Partiful texts you. What you type is hidden. A 10-digit US number works, and so does a number with its country code, like `+1`. Login needs a real terminal, so an agent can't log in for you.

Your login is saved in `partiful/credentials.json` in your user config folder. `partiful auth status` tells you if you're logged in, and `partiful auth logout` removes the saved login.

## Quick start

List your upcoming events:

```bash
partiful events list --when upcoming --pretty
```

The events come back in `data.items`, like this (made up data):

```json
{
  "ok": true,
  "data": {
    "items": [
      {
        "eventId": "evt_example123",
        "title": "Board Game Night",
        "start": "2027-01-16T19:00:00-08:00",
        "end": null,
        "timezone": "America/Los_Angeles",
        "state": "active",
        "userRole": "host",
        "myRsvp": "going"
      }
    ]
  }
}
```

Copy an `eventId` from the list to look at one event, see who replied, or check your own RSVP:

```bash
partiful events get evt_example123 --pretty
partiful guests list evt_example123 --pretty
partiful rsvp get evt_example123 --pretty
```

`guests list` only works for events you host.

## Create an event

Try it with `--dry-run` first. That checks your input and shows the request without creating anything:

```bash
partiful events create \
  --title "Board Game Night" \
  --start 2027-01-16T19:00:00-08:00 \
  --timezone America/Los_Angeles \
  --location "The living room" \
  --dry-run
```

When it looks right, run the same command without `--dry-run`. The result includes the new `eventId`.

Times use RFC 3339 format, like `2027-01-16T19:00:00-08:00`, and time zones use names like `America/Los_Angeles`. Other options are `--end`, `--description`, `--visibility private` or `public`, `--guest-limit`, `--link "label=url"` (repeat it for more links), and `--poster-id`. Find a poster with `partiful posters search --query "disco"`.

## RSVP

```bash
partiful rsvp set evt_example123 --status going \
  --display-name "Alex Example" --party-size 1 \
  --timezone America/Los_Angeles --dry-run
```

`--status` can be `going`, `not-going`, or `interested` (Maybe). If the host asks questions, the error lists them, and you answer with `--questionnaire-response`. For events that need host approval, use `partiful rsvp apply` instead.

## Commands

| Command | What it does |
|---|---|
| `partiful --version` | Show the CLI version |
| `partiful schema [command]` | List commands, or show one command's inputs and outputs |
| `partiful doctor` | Check whether your saved login works |
| `partiful auth login` | Log in with your phone number and a texted code |
| `partiful auth status` | Show whether you're logged in |
| `partiful auth logout` | Remove the saved login |
| `partiful events list --when upcoming` or `past` | List your events |
| `partiful events get <event-id>` | Show one event |
| `partiful events create` | Create an event |
| `partiful events update <event-id>` | Change an event |
| `partiful events cancel <event-id>` | Cancel an event, optionally with a message to guests |
| `partiful events delete <event-id>` | Delete an event you own that has no guests |
| `partiful events sync --when upcoming` or `past` | Save your events to a local database |
| `partiful events offline` | Read saved events without logging in or going online |
| `partiful guests list <event-id>` | List guests and their RSVPs (hosts only) |
| `partiful guests invite <event-id> --contact "<name>"` | Invite a contact by name |
| `partiful contacts list [--query "<name>"]` | List your contacts by display name |
| `partiful rsvp get <event-id>` | Show your RSVP for an event |
| `partiful rsvp set <event-id> --status <status>` | RSVP going, not-going, or interested |
| `partiful rsvp apply <event-id> --display-name "<name>"` | Apply to an event that needs host approval |
| `partiful cohosts invite <event-id> --contact "<name>"` | Invite a cohost |
| `partiful cohosts revoke-invite <event-id> --contact "<name>"` | Cancel a pending cohost invite |
| `partiful cohosts remove <event-id> --contact "<name>"` | Remove a cohost |
| `partiful cohosts link create <event-id>` | Make a link that lets someone become a cohost |
| `partiful cohosts link revoke <event-id>` | Turn off that link |
| `partiful blasts send <event-id> --audience all-guests --message-file <file>` | Text a message to all guests |
| `partiful posters list` | List built-in posters |
| `partiful posters search --query "<text>"` | Search built-in posters |

Run `partiful help <command>` for a command's flags, for example `partiful help events create`.

## Safety

Any command that changes something on Partiful accepts `--dry-run`, which shows what would be sent without sending it.

These commands ask you to confirm before they run: `events cancel`, `events delete`, `cohosts remove`, `cohosts revoke-invite`, and `cohosts link revoke`. They only ask in a terminal. `--force` skips the question, and `--no-input` makes the command fail instead of asking.

`blasts send` texts real people. Preview it with `--dry-run` and check the message before you send it.

A cohost link lets anyone who has it become a cohost, so treat it like a password.

## Output

Every command prints one JSON object, except `help`, which prints plain text. Success looks like `{"ok": true, "data": {...}, "meta": {...}}`. Failure looks like `{"ok": false, "error": {...}, "meta": {...}}`, and the exit code tells you what kind of error it was. `--pretty` indents the JSON.

| Exit code | Meaning |
|---|---|
| 0 | Success |
| 2 | Bad input or usage |
| 3 | Login needed, expired, or needs a person |
| 4 | Permission denied |
| 5 | Not found |
| 6 | Conflict, such as an event that can't be changed this way |
| 7 | Confirmation needed |
| 8 | Partiful unavailable, or a write whose result is unknown |
| 9 | Partiful's API changed in a way the CLI doesn't expect |
| 10 | Local failure, such as a config folder or database that can't be read |

Lists return up to 25 items by default. `--limit` takes 1 to 100. To get more, use `--all --max-items <1-1000>`. If `meta.page.hasMore` is true, pass `meta.page.nextCursor` to `--cursor` for the next page.

If a write fails and it isn't clear whether it went through, check the event before you try again. The CLI never retries a write on its own.

## Offline events

```bash
partiful events sync --when past
partiful events offline --status going --since 2027-01-01T00:00:00Z --until 2027-12-31T23:59:59Z
```

`events sync` copies one list of your events (past or upcoming) into `partiful/events.sqlite` in your user config folder. `events offline` reads that copy without logging in or using the network.

- Both take `--db <path>` to use a different file, and `--limit` from 1 to 1000. Sync defaults to 1000 and offline defaults to 50.
- Offline shows events you RSVP'd going to by default. `--status all` shows every saved status.
- A past "going" RSVP means you said you'd go. It doesn't prove you went.
- Sync keeps events that were saved before, even if they drop off later lists.
- Date filters include both ends and skip events with no start time.
- Use a separate database file for each account.

## Agents

The repo includes an [agent skill](skills/partiful/SKILL.md) that teaches AI agents how to use the CLI. Agents should:

1. Run `partiful doctor` to check the login. If it needs a login, a person has to run `partiful auth login`.
2. Read JSON from stdout. There is no flag for other output formats.
3. Use `partiful schema <command>`, like `partiful schema events.create`, for exact inputs and outputs.
4. Use `--dry-run` and `--no-input`, and only use `--force` after the person approves.

## Limits

- You can't upload a custom event image. You can pick a built-in poster.
- The CLI doesn't handle payments, paid tickets, or RSVPs that require a chip-in.
- Guest lists are only available to hosts.
- `events delete` only works on an event you own that has no guests. Cancel events that have guests instead.

## Development

```bash
go mod verify
go test ./...
go vet ./...
go build ./...
```

See [Contributing](docs/CONTRIBUTING.md) for tests and release checks, and [Architecture](docs/ARCHITECTURE.md) for how the CLI works.

## License

[MIT](LICENSE)
