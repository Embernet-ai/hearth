# The block list

People and companies nobody contacts again. It is in Settings, Block list (`/settings/blocklist`). Everybody in the company can read it, so
the person about to write to somebody can see that they are on it. An admin (the owner or a super admin) adds and removes.

## What an entry holds

* A person: a name and an email address.
* A company: a name and an email domain, either one or both. `https://www.example.com/about`, `@example.com` and `Example.com` all
  become `example.com`.
* A reason, who added it, and when. Every add and remove is written to the audit log (`blocklist.add`, `blocklist.remove`).
* Removing an entry keeps it, with who removed it and when, and it shows under "Taken off". The same person or domain can be blocked again.

## What an entry covers

The match is worked out when something is read or sent. It is never copied onto a record, so a contact, company or deal made after the
entry, by hand, by an import (CRM import, ClickUp, HubSpot, Zoho) or by the mail sync, is covered the day it exists, and no record is
dropped.

* A person entry matches an email address, in any spelling (`Tom <TOM@ts-controls.com>`), and any contact whose first or extra
  address it is. It never matches by name alone.
* A company entry matches any address at the domain or a subdomain of it, any contact or deal on a company with that domain or name
  (a legal ending like Inc or LLC is ignored), and any contact at that company.

A contact, a company and a deal that the list covers show a red "Blocked" banner at the top that says who is blocked, who added them, when, and why.

## Every way Hearth contacts somebody asks the list first

| Way out | What happens to a blocked target |
|---|---|
| Mailbox: new message, with Cc and Bcc | Refused before it reaches Microsoft 365 or Google |
| Mailbox: reply (to the sender), reply to all, forward | Refused. A reply is checked against the message's real sender and recipients, not only the form |
| Email from a contact, company or deal record | Refused with the same message |
| Meeting invitation sent from a record | Refused before the meeting is booked |
| Reply to an emailed work order (`/documents/{id}/reply`) | Refused when it is queued, and checked again when it leaves the queue |
| Marketing: send an email to its segments, publish an email or a campaign | Every Mautic contact the list covers is first marked do not contact, found by address, domain and company, so Mautic leaves them out. A failure to read the list stops the send |
| Marketing: send to one contact, send a test to an address | Refused with the message |
| Marketing: add or save a person at a blocked address | Kept, marked do not contact. Lifting that mark by hand is refused while the entry is on |
| Mautic sync (every run, `hearthctl mautic-sync`) | Every Hearth contact the list covers is sent to Mautic marked do not contact (the comment starts `Hearth blocked`) and stays marked. Contacts only in Mautic are swept too. The mark is not read back as the person opting out. Taking the entry off lifts the list's mark, and never a person's own opt-out |
| MCP and API | `marketing_*` tools go through the same Mautic client, so they are covered. There is no MCP or API tool that sends a message to a person |

Nothing else in Hearth reaches a contact: calls are logged, not placed; rules notify Hearth's own people and post to webhooks; notification email goes to Hearth accounts.

## MCP tools

`blocklist_list` (add `removed` for the history), `blocklist_check` (an address), `blocklist_add` and `blocklist_remove`, read and write like the pages.
The service checks the caller is an admin, so a tool and the page answer the same.

## Refusal message

> Blocked: tom@ts-controls.com is on the block list, added by Eric on 2026-12-03 (per Eric 2026-12-03). Nobody contacts them.
