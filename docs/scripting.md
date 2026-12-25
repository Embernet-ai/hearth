# Scripts and add-ons

Sheets and Documents run scripts written in JavaScript. A script belongs to one file, runs as whoever runs it, and can do only what that person allowed. This is Hearth's answer to Apps Script and add-ons, in Hearth's own runtime.

## Where it lives

Extensions has Script editor, Executions, Script permissions and Add-ons. Anyone who can edit a file edits its scripts. The editor has Editor, Triggers, Executions, Permissions, Add-on and Reference tabs.

## The runtime

Scripts run on the server in QuickJS compiled to WebAssembly (`internal/scripting`, run by wazero). The guest has no files, no network, no clock and no process. Its only way out is one bridge that checks, for every call, that the person granted the scope the call needs. Limits per run: 64 MB of memory (32 MB for a custom function), 20 s for a menu run and 30 s for a trigger or a custom function, 5,000 bridge calls, 256 KB of log, 100,000 cells written. A script that fails changes nothing: its edits are sent to the file only when the run ends well, through the same collaboration engine people edit through, so everybody sees them live.

## Permissions (scopes)

`doc.read`, `doc.write`, `records.read`, `records.write`, `fetch`, `ui`. A person grants them per script, once, from the prompt a run shows when it needs one, and takes them back under Script permissions. A trigger set up by a person uses the scopes that person granted. Custom functions in cells read the sheet and nothing else, so a viewer sees them answer with no prompt.

## What a script can call

* `Sheets.active()`: `getSheets`, `getSheetByName`, `getActiveSheet`, `insertSheet`, `deleteSheet`; a sheet has `getRange`, `getDataRange`, `appendRow`, `insertRowsBefore`, `deleteRows`, `getLastRow`, `setFrozenRows` and more; a range has `getValues`, `setValues`, `setFormula`, `setBackground`, `setFontWeight`, `setNumberFormat`, `merge`, `sort`, `setNote`, `clear` and more. Rows and columns count from 1.
* `Docs.active()` (also `DocumentApp.getActiveDocument()`): `getBody`, `getText`, `getSelection`, `getCursor`, `append(text)`, `replace(find, with, all)`. The body is a list of blocks, shaped like Apps Script's: `getParagraphs`, `getTables`, `getLists`, `getChild(i)`, `appendParagraph(text)`, `insertParagraph(i, text)`, `appendListItem(text, numbered)`, `appendTable(rows)`, `appendHorizontalRule`, `replaceText(regex, text)`, `findText(regex)`, `clear`. A paragraph has `setText`, `setHeading(DocumentApp.ParagraphHeading.HEADING2)` and `editAsText()`; text has `setBold`, `setItalic`, `setUnderline`, `setStrikethrough` and `setLinkUrl` for the whole paragraph or `(start, endInclusive, on)`, plus `insertText`, `appendText` and `deleteText`; a table has `getRow`, `getCell(r, c)`, `appendTableRow(values)` and `removeRow`, and a cell `getText` and `setText`. `getSelection()` answers the paragraphs, lists or tables the person selected, each with its start and end offsets and whether it is only part of the block, and `getCursor()` the paragraph and offset of the cursor; both are null when the page reported none. An element names its block by position, so after a script inserts or removes blocks above it, it asks the body again. A run's changes reach the document as one edit when the run ends, and a run that fails changes nothing; a person who types while a script runs makes the edit stale, and the script is asked to run again. A list is one child of the body (read its items with `getItems`), not one child per item.
* `UI.alert`, `UI.toast`, `UI.dialog` (a form that calls a function on submit), `UI.html` (a sandboxed panel that reaches the script only through `hearth.run(fn, args)`), `UI.menu(name).item(label, fn).add()`.
* `Utilities`, `Session.user()`, `Storage`, `console.log`.
* `Fetch.get(url)` and `Fetch.post(url, body, {contentType, headers})` call a web address on a host the person listed under Script permissions and answer `{body, type}`. An object body goes as JSON, text as text; `Authorization` and a script's own headers can be set, `Cookie` and the headers that frame a request cannot. Both go through the guarded fetcher (no private addresses, ports 80 and 443 only, a size cap and a time cap), a POST is never cached and a redirect on a POST is not followed, so the body goes only where it was addressed. A run makes at most 100 web calls.

The Reference tab in the editor lists them all.

## Triggers

`onOpen(e)` runs when someone who can edit opens the file, `onEdit(e)` after a person edits a cell (never for a script's own edits). Installable triggers (open, edit, time) are set up on the Triggers tab and run as the person who set them: every 1, 5, 10, 15 or 30 minutes, every few hours, daily, weekly or monthly in the person's own time zone. A trigger that fails ten times in a row switches itself off and says so. A time trigger can also run a function of an add-on the person installed (Triggers tab, "Add-on: ..."): it belongs to that file, runs as that person with the scopes they gave the add-on and the add-on's own store, and goes when they remove the add-on.

## Custom functions

A top level function is callable from a cell: `=TRIPLE(B2)`. A range arrives as a list of rows, a cell as its value; a returned list of rows fills the cells below and to the right, a flat list is a column. A name ending in an underscore is private. A built in function of the same name wins.

A sheet can have hundreds of cells calling one function, and every call is a script runtime on the server, so the server shares them out: only a few run at once, each person has a share of those, and the rest wait in a line of their own, served in turn with everyone else's. A big sheet slows its own owner's cells and leaves other people's sheets alone; a person with more than 1,000 calls waiting gets `#ERROR!` on the extra ones.

## Add-ons

An admin publishes a file's script as an add-on (Add-on tab): a name, where it runs, and the scopes it asks for. Everyone finds it under Extensions, Add-ons, Get add-ons, reads its code, and installs it with the scopes they choose. After that its `onInstall` and `onOpen` run, its menu appears under Extensions, and its functions work in their cells. Removing it undoes all of that. Withdrawing an add-on stops it for everybody.

## Audit

Every run is kept (Executions) and written to the audit log: `script.run`, `script.save`, `script.grant`, `script.trigger.add`, `script.trigger.remove`, `script.trigger.off`, `addon.publish`, `addon.install`, `addon.remove`, `addon.withdraw`, `addon.run`.

## Assistants

`scripts_read`, `scripts_write`, `scripts_run` and `scripts_runs` are tools on Hearth's MCP, so Hearth's own assistant and any assistant a person connects can read, write and run scripts as that person, inside the same permissions.
