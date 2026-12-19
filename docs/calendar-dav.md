# Calendar and contacts on your phone (CalDAV and CardDAV)

Your phone or computer can read and change your Hearth calendar and the contacts you can see, through its own calendar and contacts apps.

1. Open **Calendar** and find **Phone and desktop calendar apps**.
2. Name the device and press **Make an app password**. The user name and password show once. Copy them.
3. Add an account of type CalDAV (calendar) or CardDAV (contacts) on the device. The server is your Hearth address followed by `/dav/cal/` for the calendar and `/dav/card/` for contacts. Most apps also find them from your Hearth address alone.

What the app sees and does:

- **Calendar:** your own events, read and write. Calendars colleagues shared with you appear beside it, read and write where they gave you edit. Work that falls due and department events show but are changed in Hearth. A repeating event is one file with its rule, its excluded dates (EXDATE) and its changed occurrences (RECURRENCE-ID), both ways. Hourly repeats, extra dates (RDATE) and a change that applies to "this and all future" occurrences in one file are refused with a message, so nothing is quietly dropped.
- **Contacts:** the CRM contacts you can see, read and write. A contact you add from the phone is yours in the CRM.
- Each device has its own app password. Remove one on the same page and that device is out at once.

An app password reaches only these two endpoints. It cannot open Hearth in a browser. The code is `internal/dav`; the tests drive it with a real CalDAV and CardDAV client.
