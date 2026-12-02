# What an assistant can do through Hearth's MCP

An assistant signed in through Hearth's MCP endpoint does what the person signed in
does, with their rights. Every tool runs the same service the page runs, so the
permission check, the audit row and the cascade are the page's.

Nothing is deleted. `archive` keeps the record with its history, takes it out of the
normal lists and search, and `restore` brings it back exactly as it was. Both write
an audit row naming who did it. A person who may not use the Delete button on the
page gets a refusal, and a record that is already archived (or not yet) answers a
clean not-found.

| Tool | What it does |
|---|---|
| `archive`, `restore`, `list_archived` | Work orders, tasks, docs, wiki pages, notes, assets, purchase orders, calendar events, companies, contacts, deals, activities, sites, follow-ups, parts, time entries, comments, attachments. |
| `create`, `update` | Make any kind of document, with department, assignee, due date, priority and parent; change status, title, body, assignee, due date and priority. |
| `assign` | Set who a work order or task is assigned to, or unassign everyone. |
| `add_comment`, `list_comments`, `edit_comment` | The comment thread on a document. |
| `log_time`, `list_time` | Your own time, through the same approval as the Time page. |
| `calendar_list`, `calendar_create` | Your calendar, and new events (events are archived and restored with `archive` and `restore`, type `event`). |
| `list_attachments` | The files on a document. |
| `crm_list_sites`, `crm_create_site`, `crm_update_site` | A company's sites. |

Archiving a company takes its people off it; restoring the company puts them back.
