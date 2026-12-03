package emberops

import (
	"context"
	"net/url"
)

// The emberops_hearth helpers for time, beyond upsert/bulk_upsert.

// TimeEntryResult is what upsert_time_entry and timer_stop answer.
type TimeEntryResult struct {
	Timesheet string `json:"timesheet"`
	Row       string `json:"row"`
	Modified  string `json:"modified"`
}

// UpsertTimeEntry creates or updates one Timesheet Detail row by values["hearth_id"],
// filing it in its employee's Timesheet for the day. values must name the
// employee ("hearth:<principal id>") even when updating.
func (c *Client) UpsertTimeEntry(ctx context.Context, values map[string]any) (TimeEntryResult, error) {
	var r TimeEntryResult
	err := c.Call(ctx, "emberops_hearth.api.upsert_time_entry", map[string]any{"values": values}, &r)
	return r, err
}

// TimerStart starts the calling person's timer. One at a time per person.
func (c *Client) TimerStart(ctx context.Context, task, workOrder, note string, tags []string) error {
	args := map[string]any{"note": note, "tags": tags}
	if task != "" {
		args["task"] = task
	}
	if workOrder != "" {
		args["maintenance_work_order"] = workOrder
	}
	return c.Call(ctx, "emberops_hearth.api.timer_start", args, nil)
}

// TimerStop stops the calling person's timer and books it as the time entry
// with this Hearth id.
func (c *Client) TimerStop(ctx context.Context, hearthID, note string) (TimeEntryResult, error) {
	var r TimeEntryResult
	args := map[string]any{"hearth_id": hearthID}
	if note != "" {
		args["note"] = note
	}
	err := c.Call(ctx, "emberops_hearth.api.timer_stop", args, &r)
	return r, err
}

// WeekLoadResult is one person's week against their capacity.
type WeekLoadResult struct {
	Employee        string `json:"employee"`
	WeekStart       string `json:"week_start"`
	Minutes         int    `json:"minutes"`
	CapacityMinutes int    `json:"capacity_minutes"`
}

// WeekLoad is the minutes an employee logged in the seven days from weekStart
// (YYYY-MM-DD; empty for this Monday), next to their capacity. Soft-deleted
// entries are not counted. employee is a Frappe name; empty means the caller.
func (c *Client) WeekLoad(ctx context.Context, employee, weekStart string) (WeekLoadResult, error) {
	q := url.Values{}
	if employee != "" {
		q.Set("employee", employee)
	}
	if weekStart != "" {
		q.Set("week_start", weekStart)
	}
	var r WeekLoadResult
	err := c.CallGet(ctx, "emberops_hearth.api.week_load", q, &r)
	return r, err
}

// HRMSLeaveDoctype is what time_off_backend answers on a site that has HRMS.
const HRMSLeaveDoctype = "Leave Application"

// TimeOffBackend is the doctype that stores time off on the site: Leave Application with
// HRMS, which cancels and refiles rather than editing a decided request, else Hearth Time
// Off Request.
func (c *Client) TimeOffBackend(ctx context.Context) (string, error) {
	var dt string
	err := c.CallGet(ctx, "emberops_hearth.api.time_off_backend", url.Values{}, &dt)
	return dt, err
}

// PersonEvents is the Events on one person's calendar, Private ones included: the ones they own or take part in, in a window
// (starts before startsBefore, ends at or after endsAfter, both "YYYY-MM-DD HH:MM:SS" or empty). Frappe hides a Private Event
// from everyone but its owner, the service account too, so this goes through the addon, which answers for the named person only.
func (c *Client) PersonEvents(ctx context.Context, person, startsBefore, endsAfter string, archived bool) ([]Row, error) {
	ctx = c.asService(ctx) // Hearth names the person from its own identity; the addon answers for that person only
	q := url.Values{"person": {person}}
	if startsBefore != "" {
		q.Set("starts_before", startsBefore)
	}
	if endsAfter != "" {
		q.Set("ends_after", endsAfter)
	}
	if archived {
		q.Set("archived", "1")
	}
	var rows []Row
	err := c.CallGet(ctx, "emberops_hearth.api.person_events", q, &rows)
	return rows, err
}

// PersonEvent is one Event by Hearth id when it is on that person's calendar, else (nil, nil).
func (c *Client) PersonEvent(ctx context.Context, person, hearthID string) (Row, error) {
	ctx = c.asService(ctx) // Hearth names the person from its own identity; the addon answers for that person only
	var r Row
	err := c.CallGet(ctx, "emberops_hearth.api.person_event", url.Values{"person": {person}, "hearth_id": {hearthID}}, &r)
	return r, err
}

// PersonEventArchive archives (or restores) an Event on that person's calendar. found is false when it is not theirs; wasArchived
// is the state it was in.
func (c *Client) PersonEventArchive(ctx context.Context, person, hearthID string, archive bool) (found, wasArchived bool, err error) {
	ctx = c.asService(ctx) // Hearth names the person from its own identity; the addon answers for that person only
	flag := 0
	if archive {
		flag = 1
	}
	var out *struct {
		WasArchived bool `json:"was_archived"`
	}
	err = c.Call(ctx, "emberops_hearth.api.person_event_archive", map[string]any{"person": person, "hearth_id": hearthID, "archived": flag}, &out)
	if err != nil || out == nil {
		return false, false, err
	}
	return true, out.WasArchived, nil
}

// EventOwner is the owner's email of the Event with this Hearth id, or "" when there is none. It is all the addon tells: the
// calendar sync has an id and no person, and asks this, then reads or changes the event through the person calls.
func (c *Client) EventOwner(ctx context.Context, hearthID string) (string, error) {
	ctx = c.asService(ctx) // Hearth names the person from its own identity; the addon answers for that person only
	var owner *string
	if err := c.CallGet(ctx, "emberops_hearth.api.event_owner", url.Values{"hearth_id": {hearthID}}, &owner); err != nil || owner == nil {
		return "", err
	}
	return *owner, nil
}

// PersonEventUpdate changes the text and times of an Event on that person's calendar. found is false when it is not theirs.
func (c *Client) PersonEventUpdate(ctx context.Context, person, hearthID string, values map[string]any) (found bool, err error) {
	ctx = c.asService(ctx) // Hearth names the person from its own identity; the addon answers for that person only
	var out *struct {
		Name string `json:"name"`
	}
	err = c.Call(ctx, "emberops_hearth.api.person_event_update", map[string]any{"person": person, "hearth_id": hearthID, "values": values}, &out)
	return out != nil, err
}
