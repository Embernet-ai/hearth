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
| `archive`, `restore`, `list_archived` | Work orders, tasks, docs, wiki pages, notes, assets, purchase orders, calendar events, maintenance schedules, logged calls, forms, social posts, marketing emails, campaigns, segments and people (`marketing_contact`), companies, contacts, deals, activities, sites, follow-ups, parts, time entries, comments, attachments. Also spaces, teams, webhooks, rules, saved views (documents and CRM), CRM custom fields, canvas cards and lines, downtime entries, checklist lines and favorites: removing any of them archives it, restoring brings it back whole (a space with its grants and managers, a team with its members and the access it gave, a rule switched as it was). Types: `space`, `team`, `webhook`, `rule`, `view`, `crm_view`, `property` (give `kind`), `canvas_node` and `canvas_edge` (give `canvas_id`), `downtime` (give `document_id`, the asset, to list), `checklist_item` (give `document_id` to list), `favorite` (give `kind`). Spaces, teams, webhooks, rules and custom fields need an owner or super admin, as on the pages. |
| `create`, `update` | Make any kind of document, with department, assignee, due date, priority and parent; change status, title, body, assignee, due date and priority. |
| `create_purchase_order` | Make a purchase order for a supplier, by name or id. An unknown supplier is refused and the choices are named. |
| `new_in_halyard`, `open_in_halyard` | Make a blank document, sheet or presentation, or take an existing file (documents, sheets, presentations and PDFs), and open it in the Halyard app the person is signed in to on their own computer. Hearth sends it over the live stream Halyard already holds open, so it works from an assistant that runs in the cloud. A person's own Halyard only; the file is the Hearth file with the person's own rights. |
| `assign` | Set who a work order or task is assigned to, or unassign everyone. |
| `add_comment`, `list_comments`, `edit_comment` | The comment thread on a document. |
| `log_time`, `list_time` | Your own time, through the same approval as the Time page. |
| `daily_report`, `list_daily_reports` | File your own daily report for today (or add to it with `append`), and read your own reports and whether today is filed. Same department, one-a-day rule and audit as the Daily report page; only ever today. |
| `calendar_list`, `calendar_create` | Your calendar, and new events (events are archived and restored with `archive` and `restore`, type `event`). |
| `list_attachments` | The files on a document. |
| `crm_list_sites`, `crm_create_site`, `crm_update_site` | A company's sites. |

Archiving a company takes its people off it; restoring the company puts them back.

Forms, social posts and marketing emails, campaigns and segments live in other apps. Archiving one
pauses or unpublishes it there and records what state it was in, who archived it and when; restoring puts
back exactly that state. A post that is already published cannot be archived, because it is out on its channel.

| Tool | What it does |
|---|---|
| `forms_list`, `forms_create`, `forms_update`, `forms_responses` | Forms, their questions and state, and the answers. |
| `social_channels`, `social_posts`, `social_create` | Connected accounts, posts, and making a post as a draft, scheduled or now. |
| `marketing_emails`, `marketing_email_save`, `marketing_campaigns`, `marketing_campaign_save`, `marketing_segments`, `marketing_segment_save`, `marketing_contacts`, `marketing_contact_save` | The Marketing page: emails, campaigns, segments and the people on them. |
| `service_report` | The service report of a department between two dates, as the page's CSV. |
| `blocklist_list`, `blocklist_check`, `blocklist_add`, `blocklist_remove` | The block list of people (name and email) and companies (name and email domain) nobody contacts: list it, check an address, add an entry with a reason, take one off. Admins change it, every change is audited, and every way Hearth contacts somebody refuses a blocked target. See `docs/blocklist.md`. |
| `scripts_read`, `scripts_write`, `scripts_run`, `scripts_runs` | The scripts of a sheet or document: read the files, save them, run a function as the connected person, and see the recent runs. A script runs only with the permissions that person granted under Extensions, Script permissions; an assistant cannot grant one. See `docs/scripting.md`. |
| `retention_status`, `retention_set`, `retention_remove`, `retention_run`, `retention_restore`, `legalhold_place`, `legalhold_release`, `ediscovery_search`, `usage_report` | Retention policies, legal holds, eDiscovery search and the usage report. Admins change them; every change is audited and every archive restores (see workspace.md). |
| `devices_list`, `device_revoke`, `rooms_list`, `room_add`, `room_archive`, `room_book`, `room_cancel` | Signed-in devices, and rooms and their bookings. |
| `mail_folders`, `mail_list`, `mail_read`, `mail_search`, `mail_send`, `mail_archive` | Your mailbox on the company mail server: folders, a page of a folder, read, search, send, and archive a message. Nothing is deleted. |
| `wiki_list`, `wiki_read`, `wiki_write`, `wiki_archive` | The team wiki: read, write a new version, archive and restore a page. |
| `machine_post`, `machine_info`, `machine_jobs`, `machine_job_add`, `machine_job_set`, `machine_pending`, `machine_run_done`, `machine_settings_set`, `machine_holidays`, `machine_holiday_set` | The Machine, the company's locked system channel (admins only, every use audited): post in it as the system, list and change its scheduled jobs, add a job (a message on a schedule, or a prompt an assistant runs and closes with `machine_run_done`), set its time zone and the company holidays. The first job names everyone who has not filed the last working day's daily report. |

Archiving a marketing person marks them do not contact, tags them `archived` and takes them out of their segments, and records what they held; restoring puts the same do-not-contact state, tags and segments back.

## Through the Fireball Hub

The Fireball Hub (hub.fireballz.ai/mcp) reaches this same endpoint for a person who signed in at the Hub. The Hub checks the
person's Vord token and its own policy, then calls `/mcp` with a signed assertion as the bearer: typ `fb-assert+jwt`, issuer
`fireball-hub`, audience `hearth`, ML-DSA-87 (EdDSA as the fallback), valid for 60 seconds. Hearth verifies it against the Hub
core's key set (`HEARTH_HUB_JWKS_URL`, chart value `mcp.hubJwksUrl`), looks the person up by their Vord subject exactly as it does for
a Vord access token, and applies the same required role and the same rights. Nothing about what a person may do changes: the
tools, their names, arguments and answers are these. A person with no Hearth account is refused, not provisioned.

`docs/mcp-catalogue.json` lists every tool with its arguments and whether it writes. It is the superset a deployment with every
app switched on offers, and a test keeps it equal to the code, so the Hub's Hearth module (generated from it) cannot fall behind.
After adding or changing a tool: `HEARTH_UPDATE_CATALOGUE=1 go test ./internal/api -run MCPCatalogue`.
