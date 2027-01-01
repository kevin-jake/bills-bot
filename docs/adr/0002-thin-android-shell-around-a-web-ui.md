# A thin Android shell around a server-rendered web UI

The Telegram bot becomes an app for two people. The Go backend serves the screens as web pages,
and the APK is a small wrapper that shows them and schedules every Reminder on the phone itself,
from the schedule it last fetched. We chose this because the homeserver is not reliable enough to
be the only thing that can remind the household (it hung on 2026-12-21), and because two
sideloaded phones make every reinstall a manual job.

## Considered Options

- **Fully native Android app over a JSON API.** Rejected: every screen change means rebuilding
  and reinstalling on both phones, and it is several times the code for two users.
- **Web app only, added to the home screen.** Rejected: a web page cannot schedule a notification
  for later by itself, so Reminders would stop whenever the server did.
- **Thin shell around a web UI (chosen).** The existing domain, tracker, storage and report
  packages stay; only the Telegram layer is replaced.

## Consequences

- The screens need the server to be reachable. Only Reminders work without it.
- A phone that has not synced since the other person paid may show one stale Reminder. An extra
  nag is the safe direction to fail.
- The Reminder schedule the phone fetches is the one contract between the shell and the server.
  Changing its shape means a new APK; changing anything else does not.
