# Mail

Hearth reads and sends your company mail on your own mail server. Each person has their own mailbox in Hearth, and the mail stays on
your server. Mox, the EmberNet mail app, is the server we run. Any server that speaks IMAP and SMTP works the same.

## Set it up

An admin opens **Settings, Mail server** and gives the server's name for reading (IMAP) and for sending (SMTP), each with its port and
its security: TLS, STARTTLS or none. Use TLS on a link you do not own. The settings are written to the audit log.

Each person then opens **Mail** in the left rail, gives their address and password, and presses **Connect**. Hearth signs in to prove
the mailbox before it keeps anything. The password is sealed with the install's encryption key (`HEARTH_ENCRYPTION_KEY`) and is used
only to read and send that person's mail. **Disconnect** forgets it; the mail itself stays on the server.

## Using it

- **Read.** The folders and the newest messages are on the Mail page, unread in bold. Open a message to read it and mark it read.
- **Write.** **Write** opens a message to send from your own address. A reply fills in the sender and the subject.
- **Archive.** A message moves to the Archive folder. Hearth never deletes mail.
- **Search.** The assistant tools search a folder by words and dates.

Every send is written to the audit log with the addresses and the subject, never the body.

## Tools

An assistant connected to Hearth can use your mailbox as you: `mail_folders`, `mail_list`, `mail_read`, `mail_search`, `mail_send` and
`mail_archive`. See [MCP tools](mcp-tools.md). A token that is not a person has no mailbox and is told to connect one.

## For developers

`internal/mail` is the service: `SetServer`, `Connect`, `Folders`, `List`, `Read`, `Search`, `Archive`, `Send`, and `Append`, which files a
raw message into a mailbox for an import. The tests run against a real Mox with `HEARTH_TEST_MOX` set to its host.
