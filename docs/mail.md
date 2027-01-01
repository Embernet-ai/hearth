# Mail

Hearth reads and sends your company mail on your own mail server. Each person has their own mailbox in Hearth, and the mail stays on
your server. Mox, the EmberNet mail app, is the server we run. Any server that speaks IMAP and SMTP works the same.

## Set it up

An admin opens **Settings, Mail server** and gives the server's name for reading (IMAP) and for sending (SMTP), each with its port and
its security: TLS, STARTTLS or none. Use TLS on a link you do not own. The settings are written to the audit log.

Each person then opens the Mail page at `/mail/box`, which the left rail does not list, gives their address and password, and presses **Connect**. Hearth signs in to prove
the mailbox before it keeps anything. The password is sealed with the install's encryption key (`HEARTH_ENCRYPTION_KEY`) and is used
only to read and send that person's mail. **Disconnect** forgets it; the mail itself stays on the server.

## Using it

- **Read.** The folders and the newest messages are on the Mail page, unread in bold. Open a message to read it and mark it read.
- **Write.** **Write** opens a message to send from your own address. A reply fills in the sender and the subject.
- **Archive.** A message moves to the Archive folder. Hearth never deletes mail.
- **Search.** The assistant tools search a folder by words and dates.

Every send is written to the audit log with the addresses and the subject, never the body.

## The mail server app

Install **Mail server (Mox)** from the Store beside Hearth and Hearth finds it: the mail server settings fill in (IMAP 143 and
submission 587 inside the cluster), the mail domain is read from the app, and the admin API is wired with the app's own password. An
admin's saved settings still win. The app's admin API gives the domain's DNS records (MX, SPF, DKIM, DMARC, MTA-STS) with
`DomainRecords`; they are read from the running server, never typed.

## Group addresses and aliases

**Group addresses** (Mail, then Group addresses) are an address on the mail domain that reaches many people: sales@, support@, a
department. An admin makes one from a team (its members' mailboxes), a CRM audience list (people with an address), or typed addresses,
and **Update members** makes the address follow its source again. **Archive** takes the address off the mail server and keeps the
record and members, and **Restore** puts it back. An admin can give a mailbox another address (billing@ to one person) and take it
off again; everybody sees their own addresses.

## Templates and mail merge

**Templates** keep the mail you write again and again, shared with everybody (an admin makes those) or your own. **Write** has a
Template picker. **Send to many** sends one message each from your own mailbox to an audience list and the people you type, with
`{{first_name}}`, `{{name}}` and `{{email}}` filled in for each person, up to 1,500 at a time. A field that is not one of those three
is refused before anything is sent, the send is written to the audit log once with the count, and the people it did not reach are named.

## Tools

An assistant connected to Hearth can use your mailbox as you: `mail_folders`, `mail_list`, `mail_read`, `mail_search`, `mail_send` and
`mail_archive`. See [MCP tools](mcp-tools.md). A token that is not a person has no mailbox and is told to connect one.

## For developers

`internal/moxadmin` drives the Mox admin API, and `internal/mailtools` holds templates, merge and group addresses. `internal/mail` is the service: `SetServer`, `Connect`, `Folders`, `List`, `Read`, `Search`, `Archive`, `Send`, and `Append`, which files a
raw message into a mailbox for an import. The tests run against a real Mox with `HEARTH_TEST_MOX` set to its host.
