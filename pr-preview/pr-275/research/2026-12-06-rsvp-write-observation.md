# RSVP write observation, 2026-12-06

Sanitized first-party web capture of one RSVP tap. Auth and cookie headers
were removed. Identifiers below are examples, not live account values. No
automated test replays this capture against Partiful.

Each Going, Maybe, and Declined tap is one POST
`https://api.partiful.com/addGuest` with `content-type: application/json`,
origin `https://partiful.com`, and a Firebase ID token. The body is:

```json
{
  "data": {
    "params": {
      "eventId": "event-example",
      "rsvp": {
        "_discoverSource": null,
        "name": "Example Attendee",
        "count": 1,
        "plusOnes": [],
        "message": null,
        "emailInvitationId": null,
        "shouldFollowOrgs": false,
        "status": "DECLINED",
        "guestId": "guest-example",
        "timezone": "America/Los_Angeles",
        "password": null
      }
    },
    "client": "web",
    "amplitudeDeviceId": "<device>",
    "amplitudeSessionId": 1796579089464,
    "userId": "<uid>"
  }
}
```

Maybe uses `"status": "MAYBE"`. Going uses `"status": "GOING"`. `guestId` is
the caller's existing guest document on that event. The web client reads it
from `getGuests` (`includeInvitedGuests: true`) before the tap. Create-mode
requests that have no guest document were not part of this capture; the CLI
still omits `guestId` in that case.

HTTP 200 completion:

```json
{
  "result": {
    "data": {
      "isNew": false,
      "previousStatus": "SENT",
      "invitedCommunityCount": 0,
      "id": "guest-example",
      "name": "Example Attendee",
      "status": "DECLINED",
      "count": 1,
      "plusOnes": [],
      "linkedPlusOneFailures": []
    }
  }
}
```

The same object with `"status": "MAYBE"` was described for Maybe. The CLI
accepts a completion only when `result.data` is an object, `status` equals
the submitted status, `id` is non-empty, and `id` equals `guestId` when one
was sent.

Public web assets from the same day (`build-TfctsWXpff2fKS`, deployment
`dpl_CchuYQoMNP1eT1wck7yiQ1wEVtBm`) show two more product gates:

- `enableWaitlist` with `atCapacity` or `waitlistGuestCount > 0` replaces the
  RSVP buttons with "Join waitlist" unless the current guest is already
  `GOING`. That screen does not offer decline. Decline remains `addGuest`
  status `DECLINED` for guests who can still change an existing Going RSVP.
  It is not a remove-from-event or remove-from-waitlist call.
- Host questions are `event.questionnaire.questions` on the latest
  `questionnaireVersions` entry (`id`, `text`, `required`, `type`, `options`).
  A select question's options are strings. Maybe and Going submit
  `questionnaireResponse.questionnaireVersion` =
  `questionnaireVersions.length - 1` and `answers` keyed by question id.
  Declined skips the question step.
