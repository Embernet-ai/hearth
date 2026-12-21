# Schedule & Time

A schedule, a time clock and labor in one tab of Hearth's Time area, built on what Hearth already has: a punch starts or stops a time entry,
timesheet approval is the time approval Hearth already runs, time off stays the Time off module, a location is a company site, and a published
shift is a calendar event. Messaging, the newsfeed, announcements and point-of-sale sync are not part of it.

It is on by default in both back ends and has no switch.

## The page

Schedule & Time sits in the left pane directly below Tools, and each part of it is its own screen with its own address, chosen from the tool's own
navigation: the schedule (`/schedule`: a toolbar with location, week navigation, Day, Week or Month, group by employee, position or location, Templates, Copy
week and Publish N changes, a strip of numbers that each open the list behind them, and the grid), shifts and open shifts (`/schedule/shifts`), swaps and
drops (`/schedule/requests`), availability (`/schedule/availability`), the time clock and punches (`/schedule/clock`), approvals (`/schedule/approvals`:
time off, swaps, drops, claims, availability and flagged punches), positions (`/schedule/positions`), locations and geofence (`/schedule/locations`), rules
and settings (`/schedule/settings`) and the payroll export (`/schedule/payroll`). Positions and locations are for managers; settings and payroll are for admins.

At the top of every screen, a manager picks whose schedule and time it shows: themselves (the start), anybody they manage, or everyone they manage. Anybody
who is not a manager only ever sees themselves. Approvals lists the whole queue until one person is picked, then only what that person asked for. On a phone
the grid shows one day at a time, with the days as tabs.

The grid has an open shifts row, chips colored by position (dashed while unpublished), and a footer of hours and headcount for each day. Click an empty cell to
add a shift, click a chip to change or remove it, or drag a chip to another day or person. The shift form has the date, start, end, a break of none to 60
minutes, a repeat (this day, every 1 to 8 weeks, or weekdays, until a date), location, position, employees (none makes an open shift) and notes.

A person's **Scheduling & time** tab is on their profile (`/people/{id}/scheduling`): positions, locations, managers to notify, pay type, default rate, wages by
position with the date each starts, hire date, employee ID, hide from the schedule, geofence exemption, kiosk PIN, availability, preferred hours, shift alarm,
documents with expiry dates, private notes and late, no-show and sick callout counts.

## Who may do what

The same rule that decides a person's time off decides their swaps, drops, claims and availability: their named approver, a manager of their department, a super
admin, or anybody with the People capability, and never the person. Managers (those, Time admins, and anybody who manages a department) build the schedule.
Admins (super admin or People) hold wages, pay and the company settings. Everybody else works with their own.

Swaps, drops and open-shift claims always need a manager. Nothing approves itself.

## Warnings

Putting a shift on the schedule, and approving a swap or a claim, checks: overtime over the weekly limit (40 hours by default, counted per week from the week's first
day), a clash with another shift, too little rest between shifts, time marked unavailable, approved time off, a position or location the person is not set up for,
and a certification the position needs that is missing or expired. These warn and the shift is saved. The one exception is an expired certification, which refuses the
shift until a manager schedules it anyway, and that override is written to the audit log with the manager's note.

## The punch and the geofence

Each location carries its own rules: geofence on or off, a center and radius (25 to 1000 meters, 150 by default), allowed Wi-Fi or public IPs, whether a punch passes
when it is inside the radius or on an allowed IP (or both), whether the rules apply to clock in only or to clock out too, what happens outside the fence, the earliest
clock-in (15 minutes before the shift) and the automatic clock-out (60 minutes after it).

Outside the fence a punch is allowed and flagged. Its distance, the device position and accuracy, the network address and whether it passed are kept (`time_punches`),
and flagged punches show on Approvals above the hours. A location can be set to refuse a punch outside the fence instead. People marked exempt are never judged. A kiosk
punch skips GPS and relies on the location's IP list: the tablet picks a person, they type their PIN (stored hashed; five wrong PINs lock that person's kiosk for five
minutes) and the tablet has to be on an allowed network. The evidence is in `time_punches`, with a key of its own and the time entry it ended as (`time_entry_id`; in EmberOPS the running timer and the finished entry have different ids), so it works the same with the entry in Postgres or in EmberOPS.

The automatic clock-out stops the person's timer once the location's window after the shift has passed and flags the punch for the approver. In EmberOPS only a person can stop their own timer, so there it flags the punch ("still clocked in after the shift ended") and leaves the timer for the person or their approver.

A break is the break on the shift, taken off the hours; it is not a second punch.

## Shift alarm and the daily report

Everybody's shift alarm is set on their Scheduling & time tab: minutes before the shift (60 by default) and a channel (email, push, both or off). A minute-by-minute job
sends each alarm once, as a notification that lands in the inbox, rings the person's devices when push is on, and is mailed under their email setting; off sends none.
Moving a shift or changing who holds it sets it up to be announced again.

The day's coverage is a section of the daily reports page for the people who build the schedule: per location, who is scheduled, what is open, who has punched in, who
is late, flagged punches and scheduled hours.

## Payroll

`GET /v1/payroll/gusto?from=YYYY-MM-DD&to=YYYY-MM-DD`, or the Payroll form on the Schedule page, downloads the approved time in the pay period as a CSV:
First name, Last name, Email, Employee ID, Regular hours, Overtime hours, Double overtime hours. Hours are decimals, each week's hours over the limit go in
Overtime hours, only approved entries count, and salaried people are left out. It needs the time report's access.

Gusto's own help says to enter hours as decimals in the Regular hours column and overtime in Overtime hours or Double overtime hours, and that its Smart Import matches the
columns of the uploaded sheet (https://support.gusto.com/article/999754831000000/run-a-regular-payroll-for-admins). Gusto's help pages refused our automated read (HTTP 403),
so the exact header strings were not confirmed against a downloaded template: check the match screen once when the first file is imported.

## API and tools

Every action is a `/v1` route and an assistant tool (`schedule_*`, `time_clock_*`, `payroll_gusto_csv`), run through the same handler with the caller's own identity.
See `internal/api/schedule.go` for the list. A read token cannot write. Every change writes an audit row (`shift.create`, `shift.change`, `shift.publish`,
`shift.archive`, `shift.certification_override`, `shift_request.decide`, `site.clock_rules`, `schedule_profile.change`, `wage.add`, `kiosk_pin.set`,
`time_punch.flagged`, `time_punch.review`, `schedule.settings`).

Removing a position, shift, wage, document or availability archives it, and a shift or position can be restored. Nothing is deleted. A long-term (repeating) shift is removed in one step: opening any day of it offers this day only, this and following days, the whole shift, or a date range (API: `scope` one, following, all or range, with `from` and `to`). It takes off only that person's days of the series, a manager only, and restoring with the same scope brings them back.

## EmberOPS

With `HEARTH_BACKEND=emberops` the time entry a punch starts is the time store's (a Timesheet Detail), and the rest is the copy pattern: Postgres holds the working
rows and each change is also written to a Hearth doctype of the `emberops_hearth` addon, with a resync every five minutes. A published shift is a Private `Event` owned
by the person. HRMS's Shift Type, Shift Assignment, Shift Request, Employee Checkin and Shift Location are not on the image we ship (it is Frappe and ERPNext plus the
EmberOPS apps, with no HRMS), so the addon has its own `Hearth Position`, `Hearth Shift`, `Hearth Shift Request`, `Hearth Availability`, `Hearth Wage`,
`Hearth Person Document`, `Hearth Punch` and `Hearth Site Rules`.

## Not here

A map with tiles: the geofence card draws the radius as a diagram, since a tile map would need a tile service the content policy does not allow. Dragging a shift
is a form submit under the hood, so the server says why when it refuses.
