# Event applications in the Partiful web client, 2026-12-11

The requester reported that submitting an application with a text answer and a
More/Less choice returned HTTP 200 from `POST /addGuest`. No application HAR
or raw request or response body was available. The following evidence comes
from static inspection of first-party JavaScript served on the public event
page. No authenticated call or event mutation was made during inspection.

- [RSVP flow chunk](https://partiful.com/_next/static/immutable/chunks/30jtnivsk857i.js):
  the action-to-status helper maps the Apply action to `PENDING_APPROVAL`.
  The same form forwards that status to the shared submission handler. Its
  questionnaire step builds `questionnaireResponse` with
  `questionnaireVersion = event.questionnaireVersions.length - 1` and an
  `answers` object keyed by question ID.
- [Guest mutation chunk](https://partiful.com/_next/static/immutable/chunks/3yhusjke8cf8k.js):
  the shared handler uses `addGuest` with `params: {eventId, rsvp}`, attaches a
  guest ID when a guest record exists, and reads the returned data as a guest.
- [RSVP controls chunk](https://partiful.com/_next/static/immutable/chunks/3f36id_q33ca4.js):
  the Apply action is selected separately from direct RSVP capacity and waitlist
  controls. Pending, approved, rejected, and waitlisted applicants see status
  controls instead of a new Apply action.

The CLI combines these mappings with the callable envelope in the
[December 6 capture](2026-12-06-rsvp-write-observation.md). It requires a
nonempty completion ID and the submitted `PENDING_APPROVAL` status, plus a
matching ID when updating a guest. Those completion checks are a conservative
assumption based on the shared handler and the captured direct RSVP updates.
An unrecognized completion fails closed without an automatic retry. Fake HTTP
tests exercise this assumption; they do not establish persisted application
state, host notification, or approval.
