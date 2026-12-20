# eSignature in Documents

Ask people to sign a document from the editor: Tools, then Request signatures. It matches Google Docs' eSignature (up to 10 signers, 200 fields, signature, initials, name, text and date fields, reminders, reject, a signed PDF with an audit page) and adds a signing order.

## How it works

1. Place fields from the Insert menu (Signature field, Initials field, Name field, Text field for a signer, Date signed field). Each belongs to a signer, shown by color. Click a field to change what it is or who signs it.
2. Tools, Request signatures: name the signers (an email each), choose whether they sign in order, write a message, and send. The document is frozen as it stands (its SHA-256 is recorded) and locked: nobody can edit it while the request waits, or after it is signed. Cancelling the request unlocks it.
3. Each signer gets an email through the install's own mail (Settings, Email, or the env relay) with a one-time link, `/sign/<token>`. A signer needs no Hearth account. A signer who is a Hearth person also gets a notification, and a "Review and sign" bar in the document. With an order, the next signer is mailed when the one before signs. Only a SHA-256 of the link is stored for lookup, plus a copy sealed with the install's encryption key so a reminder carries the same link.
4. The signer types or draws a signature, fills their fields (the date fills itself) and presses Finish. The page records who, when and from where (address and browser).
5. When the last signer signs, Hearth renders the document with the signatures in place, adds an audit page (document hash, signers, every event) and seals it.

Reminders: Send a reminder in the panel at any time (once in ten minutes), and automatic reminders go out after 3 days and then every 3 days, up to 9. A signer can decline, which ends the request and tells the sender. Requests expire after 30 days.

## The seal

ML-DSA-87 (FIPS 204, post-quantum), one key pair per org. The seed is sealed with `HEARTH_ENCRYPTION_KEY`; signing needs that key set. The signature covers the request id, the document hash (the frozen text plus every signer's values) and the audit hash (the signers' facts and every event). The signature, the public key and the hashes are in `hearth-esign-seal.json`, attached inside the PDF, and `/sign-verify/<request id>` recomputes the hashes from the stored request and checks the signature (add `?format=json` for the machine answer). A changed word, signature or log line fails it.

## Where it lives

`internal/esign` (requests, signing, seal, audit page), `internal/web/esign.go` and `esignpage.go` (editor API and the public page), `editor/src/esign.js` (fields and panel), migration `00133_esign.sql`. Edits are refused at `collab.Submit` and `docs.Update` while a request is pending or completed.
