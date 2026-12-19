# Editing a document together

Two people, or ten, can open the same document and type at once. Nobody's words are lost, and what one person writes shows up for
the others a moment later.

## How a person uses it

Open a document and choose **Edit**. Whoever else has the document open for editing is named above the box ("Danny is editing this
too"). Type as you normally would. Other people's changes arrive in place and your cursor stays on the words it was in. **Save**
files what everybody wrote as a new version in the history; versions are also saved on their own about once a minute while people
type, so the history shows the work as it went.

Access is the document's own. Somebody who can only view a document sees the changes arrive on the page and cannot edit.
Somebody whose access is taken back stops being able to send changes at once.

## What is under it

* Each document keeps one order of changes (`internal/collab`). A browser sends a change with the revision it was written against. The
  server rebases it over everything committed since, applies it, and tells every browser with the document open that the revision
  moved. Browsers fetch what they have not seen and rebase their own unconfirmed typing the same way. The rules are in
  `internal/collab/text.go` and `internal/web/static/collab.js`, and `internal/collab/testdata/text-vectors.json` holds the answers both
  are tested against.
* The text stays in the document row, so history, restore, folder access, archive, search and export are the same as for every other
  document. The change log (`collab_ops`, migration 00114) keeps the last 2,000 changes of each document; a browser further behind than
  that reloads the document.
* Who is in the document is kept in the server's memory and sent over the live stream; it is never stored.
* Positions count UTF-16 units, the way a browser counts them.

Sheets and slides use the same layer with their own kind of change.
