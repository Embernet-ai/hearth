# Repeating events

Add an event on the Calendar page and choose how it repeats: daily, every weekday, weekly on the days you tick, monthly on the same date or the same weekday (the first Monday, the last Friday), or yearly, every 1 or more days, weeks, months or years, ending never, on a day, or after a number of times.

Change or delete one and Hearth asks which events: **this event**, **this and following events**, or **all events**. Changing this and following splits the series there; deleting this and following keeps the removed part so it can be brought back from the archive. A deleted occurrence is kept the same way.

A repeat is worked out in the zone it was made in, so a 9:00 meeting stays at 9:00 across a clock change. The rule is a standard RFC 5545 RRULE, which is what calendar apps send over CalDAV (see calendar-dav.md), with EXDATE for skipped dates and RECURRENCE-ID for changed ones.

It sits over whichever store keeps single events (Postgres or EmberOps), in `internal/calendar` (`series.go`, `rule.go`, `withseries.go`), so the page, the feed, the assistant and the apps read the same occurrences. A department's repeating events show to its members and are changed by its managers.
