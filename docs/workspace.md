# Retention, legal hold, rooms, booking pages and the wiki

These pages are on in every Hearth. Nothing to turn on.

## Retention and legal hold

Settings, Retention and legal hold. Set how long messages, files and documents are kept: after that many days retention archives them. Nothing is deleted. An archived item leaves the lists and the search, stays in eDiscovery, and Restore puts back everything retention archived in that kind. Retention runs by itself every six hours, and Run retention now runs it on the spot.

A legal hold keeps its custodians' content out of every sweep until it is released. Name the people, or choose nobody to hold everyone's content, and add a date range if the matter has one. A released hold stays in the list with who released it and when.

Every policy, sweep, restore, hold and release is written to the audit log. Only an admin sees these pages.

## eDiscovery

Settings, eDiscovery. Search messages, documents and file names for a word, by person and date range, archived items included. Download the result as CSV. Every search is written to the audit log.

## Usage report and devices

Settings, Usage report shows each person's messages, documents, files, bookings and devices for a period, the people who were active, and the storage the organisation uses. Download it as CSV.

Settings, Devices lists the browsers and phones signed in as you, with Sign out for each. An admin sees everybody's and can sign any of them out. Signing out ends the session at once and the audit log records who did it.

## Rooms

Rooms lists the rooms and equipment people can book and what is booked this week. Book a room for a time and it goes on your calendar. A time that is taken cannot be booked twice, and back-to-back bookings are fine. Cancel a booking and the room is free again. An admin adds rooms and archives them; an archived room takes no new bookings and comes back with Restore.

## Booking pages

Settings, Booking pages. A booking page is a public link, `/book/<address>`, where anybody picks a time with you without an account. You choose the length, the gap between meetings, your hours and days, your time zone and how far ahead people can book. The times offered leave out anything already on your calendar. The guest enters a name and an email address, the booking lands on your calendar, and the guest gets a link to cancel. An address on the block list cannot book. Archive a page and the link stops answering; Restore brings it back.

## The team wiki

Wiki holds the team's handbook: pages in a tree, written in Markdown, with a revision kept for every save. Two people saving the same page cannot overwrite each other: the second save is refused and says somebody saved since. Archive a page and it leaves the tree; Restore brings it back with its history. Tick Publish on the public team site and the page is served at `/w/<id>` to anybody, with its published sub-pages as links. Pages that are not published are never served there.

## For an assistant

The same features are tools in the assistant connector: `retention_status`, `retention_set`, `retention_remove`, `retention_run`, `retention_restore`, `legalhold_place`, `legalhold_release`, `ediscovery_search`, `usage_report`, `devices_list`, `device_revoke`, `rooms_list`, `room_add`, `room_archive`, `room_book`, `room_cancel`, `wiki_list`, `wiki_read`, `wiki_write` and `wiki_archive`. A tool does what the person it acts for may do on the website.
