# RSVPs, Interest, and Applications

```bash
partiful rsvp get <event-id>
partiful rsvp set <event-id> --status interested
partiful rsvp set <event-id> --status going   --display-name "Example"   --party-size 1   --timezone America/Los_Angeles
partiful rsvp set <event-id> --status not-going   --display-name "Example"   --party-size 1   --timezone America/Los_Angeles
```

`rsvp get` returns the RSVP state or `null`. It and `events get` include
`maybeAllowed` when the event supplies the setting.

`--status interested` submits Maybe for an existing guest record. If the host
has disabled Maybe, the command returns `MAYBE_NOT_ALLOWED` before submitting.
A full event that only offers a waitlist returns `RSVP_WAITLIST_ONLY` for
going, not-going, and interested. An existing Going guest can still change
that RSVP, including declining. Declining sends `DECLINED` through `addGuest`
and does not remove the guest.

Host questions ("Questions from the hosts") shown after Maybe or Going are
returned as `RSVP_HOST_QUESTIONS_REQUIRED`, including each prompt and dropdown
options. Pass the answers with `--questionnaire-response`:

```bash
partiful rsvp set <event-id> --status going \
  --display-name "Example" --party-size 1 --timezone America/Los_Angeles \
  --questionnaire-response '{"questionnaireVersion":0,"answers":{"meal":"Vegetarian"}}'
```

Add `--dry-run` to `rsvp set` for a redacted normalized request preview.
Without `--dry-run`, the command performs current event and guest checks, then
dispatches once without prompting.

For going RSVPs, use `--plus-one` repeatedly for named plus-ones. For larger or
structured input, pass `--input <path-or->` and inspect
`partiful schema rsvp.set` for the exact JSON shape.

Paid ticketing, a required chip-in on a going RSVP, protected,
at-capacity going, and unsupported questionnaire flows fail closed. The error
names the event property. Optional chip-in or suggested-donation events use
the normal RSVP commands without payment. Required chip-in events still
allow not-going and interested. The CLI does not collect payments.

Use `--questionnaire-response <json>` or structured `--input` for supported
questionnaires; consult `partiful schema rsvp.set` for required fields.
Declines use `--status not-going`; there is no maybe write status.

## Event applications

Use `rsvp apply` when the event requires host approval (`guestAction: APPLY`).
Start with `partiful rsvp apply <event-id> --display-name "Example" --dry-run`.
If the host requires answers, `RSVP_HOST_QUESTIONS_REQUIRED` includes the
current zero-based `questionnaireVersion`, the question IDs, prompts, and
choices, and `missingQuestionIds`. Ask the applicant for any missing answers.

```bash
partiful rsvp apply <event-id> --display-name "Example" \
  --questionnaire-response '{"questionnaireVersion":6,"answers":{"reason":"I would like to help","choice":"More"}}' \
  --dry-run
```

Use the event's question IDs and exact choice strings. To read input from a
local JSON file or stdin, use `--input <path-or->` in place of field flags.
Use `partiful schema rsvp.apply` for the input shape. The default party size is
one, and the default timezone is the event timezone or UTC. The preview
redacts names, message text, and answer values.

Once the applicant approves the answers and request, omit `--dry-run` to
submit once for host approval. A successful response confirms submission;
use `rsvp get` to check the event's current status. If the event is protected,
uses unsupported ticketing, or the guest already has an active application,
the CLI returns a conflict before submitting.
