# Bringing ClickUp's customers into the CRM, sites and docs

`hearthctl clickup-crm` reads what ClickUp holds about customers that is not a task row and puts it where it belongs in
Hearth: companies, contacts, deals, sites, service history, and docs. It sits beside `clickup-gap` (tasks, comments,
attachments and time). The task stays the one task: nothing here makes a second one.

    hearthctl clickup-crm snapshot       read ClickUp (read only) and save the read as imports/clickup-crm-snapshot-<time>.json.gz
    hearthctl clickup-crm plan           compare a saved read with Hearth, write nothing
    hearthctl clickup-crm apply          write what is missing, then compare again

The token is CLICKUP_TOKEN, filled by the Job from a Secret. `plan` and `apply` take `-snapshot-key`. `-fallback` is who owns a
record whose ClickUp person has no account here (default yessid@fireballz.ai), and the ClickUp name goes on the record.
Run it from `deploy/jobs/clickup-crm.yaml`, after Hearth's own backup Job.

## What becomes what

| In ClickUp | In Hearth |
|---|---|
| A folder in "White Team Service" | A customer company (kind customer, type Client), and a link from the company to the folder, which is its service history |
| A folder in "White Team Projects" | A site of its customer, and a link to the folder. The customer comes from the job code on the folder (the service lists carry the same code), a service customer named in one of its lists, or a company Hearth already has whose name the folder names |
| A task in "Vendors" named like a company | A vendor company |
| A task in "Vendors" with an email address | A contact, under the vendor whose name the email domain spells or abbreviates, with its address as the vendor's site |
| A task in "Prospecting", "Qualified Leads" or "Proposals and Quotes" named like an opportunity | A deal at the company named before the dash (stage by list; the amount, stage and contact of a task that carries them in custom fields) |
| A task in "Partner Relationship Tracking" | The partner company (type Partner) |
| An email written in a sales or partner task | A contact at the company that holds its domain, else at the task's company |
| A task that is work about a company ("Call ... at ...") | Stays the one task, linked to the company |
| Every custom field value on a record made from a task | A CRM custom field on the company, contact or deal (stays in Hearth) |
| A chat channel or direct message | A Hearth channel with the members it had who have an account here (a private one and every direct message stays private to them), with every message and reply as it was said, by who said it, at the time it was said, and no notification. A message by somebody with no account is written under the fallback person and names who said it |
| A ClickUp doc | A wiki doc in the space it lived in (the Knowledge base for a workspace doc), linked to its customer or task |

Matching comes before making: a company is matched by web domain, then by name, then by a name Hearth's begins with; a contact by
email, then by name at the company; a deal by name at the company. A match is recorded and left as it is. Every record made or
matched is recorded in `external_refs` under source `clickup-crm`, so a second run finds nothing missing and writes nothing.
Owners are the ClickUp assignee matched by email then name, or for a customer the person who worked its folders most, else the
fallback.

## Proof

`plan` prints planned, present and missing by kind (companies, sites, contacts, deals, docs, links). After `apply` every
missing column reads zero.
