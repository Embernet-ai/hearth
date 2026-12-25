# 🔥 Hearth

### The workspace you own. Not rent. Not "license." Not "subscribe to." **Own.**

Email, messages, docs, tasks, calls, CRM, time off, daily reports, and agents. The plant floor (assets, work orders, maintenance, parts) is EmberOps' job, not Hearth's. One Go binary, Postgres,
OpenSearch, and Garage for storage. That is the whole deployment. It runs on your box, in your building, on your
electricity bill, and answers to exactly one landlord: **you.**

**It is free. All of it. Including the parts everyone else charges you for.**

Single sign-on is not a premium feature here. Neither is the audit log. There is no Business plan, no Enterprise plan,
no Business Plus Pro Max Ultra plan, and no "contact sales," because there is only one tier and you are already on it.
Congratulations. You're Enterprise now. You're welcome.

> *"I looked at what my company was paying to rent its own fucking to-do list back from a SaaS vendor, and I said
> 'absolutely not' out loud, in a meeting, to people who did not ask. Then I went home and wrote this. In Go. With a
> White Monster. A big one. I did not sleep. I did not need to. Spite is a renewable resource."*

⚠️ **DISCLAIMER**: No SaaS vendors were harmed in the making of this README. (Several were roasted. On an open flame.
Until crispy. Then I put them out with a White Monster and lit them again, because I'm petty and the fire's free.)

---

## 💀 Why This Exists: Fuck ClickUp, Fuck Monday, and Fuck the Rest

We are burning these bridges so we can light our way at night. Pull up a chair. It's warm by the hearth. Bring
marshmallows. The bridges are made of per-seat pricing and they burn *beautifully*.

Every single one of these apps took my company's work, put it in their building, and charged me rent to look at it.
Every month. Per human. With a price increase email every spring like a fucking allergy. So I built my own, and now
they can all go sit in the "Stuck" column together.

### 🟣 ClickUp: *"The Everything App." Everything except the shit you're looking for.*

ClickUp calls itself the everything app, and honestly? Fair. Everything is in there. Your tasks. Your docs. Your
goals. Your whiteboards. Your will to live. A notification every time a coworker *breathes* near a task. It's all in
there. You will never find any of it again, but it is *in there*. It's a junk drawer with a sales team, a Series C,
and the audacity.

- ClickUp has more views than you have tasks. List. Board. Box. Gantt. Calendar. Timeline. Workload. Table. Mind Map.
  I opened the view picker in 2024 and I'm still scrolling. Tell my kids I love them.
- Every update moves the button you use most. I'm convinced it's a cognitive fitness program. My hippocampus has abs now.
  I didn't consent to the workout. Nobody consented to the workout. Fuck the workout.
- The notifications. Jesus Christ, the notifications. Someone changed a due date on a subtask in a List I've never
  opened and my phone vibrated so hard it walked off the desk. I have PTSD from a bell icon.
- The sidebar has a sidebar. The sidebar's sidebar has settings. The settings have a Space. The Space has a Folder.
  The Folder has a List. The List has a task. The task has subtasks. The subtasks have a checklist. The checklist has
  my sanity, nested four levels deep, set to "Private."
- We left in August 2026. Getting all of our own stuff back out took two trips, which is why `hearthctl clickup-gap`
  exists. That's right: I wrote a dedicated tool for going back to my ex's place for my hoodie. They'd rearranged the
  whole apartment. The hoodie was in a Folder. In a Space. Behind a view.
  Set to "Private." **Fuck ClickUp.** I say that with my whole chest and a White Monster in my hand.

### 🌈 monday.com: *Named after the worst day of the week, and somehow it's still worse than Monday*

monday.com looks like a Fisher-Price toy that learned to invoice you. So many colors. So many little status pills.
"Working on it" in orange. "Stuck" in red. "Done" in green. My actual status is none of those. My status is "White
Monster #4, 2:47 AM, staring." They don't have a pill for that. It'd be on the Enterprise plan anyway. In a color called "Bright Invoice."

- **Seat buckets.** You can't buy the number of seats you have. You buy 3, or 5, or 10, or 15. It's a bar that only
  sells pitchers. You have 11 people? Congratulations, you're paying for 15. Four ghosts on payroll. They don't do any
  work but they cost the same as Dave, so honestly, at least they're consistent with Dave.
- Automations come with a monthly allowance, like you're twelve and you get five bucks for mowing the lawn. Run out of
  automations? The robots go on strike until the first of the month. Even the bots have a union and *you* don't.
- The feature you actually need always lives one plan up. It will live one plan up until the heat death of the universe.
  Upgrade to God Tier and the button you want is greyed out with a tooltip that says *"Available on
  God Tier+."* **Fuck Monday.** Both of them. The website and the day.

### 🧟 And the rest of the support group (fuck you too, specifically)

- **Asana**: sounds like a yoga pose and costs like a yoga studio. Neither one fixed my back. Both made me cry in
  a parking lot.
- **Jira**: not project management. It's a hostage situation with a burndown chart. The ticket has been "In Review"
  since the Obama administration. Nobody remembers who the reviewer is. The reviewer is a workflow transition now.
  The workflow has eleven states and none of them are "done," just like my therapy.
- **Notion**: a beautiful, empty, minimalist room that you pay rent on. Gorgeous. Serene. Everyone made a "Team Wiki"
  in it once. Nobody has opened it since. It's a gym membership for documentation.
- **HubSpot**: the "Starter" tier is a starter the way a free casino drink is free. We imported out of it with
  `hearthctl hubspot-import`. Delta import. Dry run by default. Walked out with every company, contact, deal, note and
  call, and I didn't even have to talk to an account manager named Chad about "growing together."
- **Slack**: the free plan hides everything older than 90 days, which is the only feature in tech that has ever
  improved my mental health. Respect. Still not paying for it. We left. Chat lives in Hearth now, with the meetings,
  on our own box, and nobody has to "huddle." Grown adults saying "huddle" at work. Fuck me.
- **Microsoft Teams**: I don't have a joke. I just wanted you to feel the dread. You felt it. Moving on.

### 📞 "Contact Sales"

The two most expensive words in the English language. "Contact Sales" is a button that means *"we are going to look at
your LinkedIn, your headcount and your Series letter, and then decide what you can afford."* It's not a price. It's a
vibe check with a quota.

I don't have a sales team. I have a `go build`, a White Monster, and zero fucks about your headcount.

### 🪪 The SSO Tax

You want your people to log in *securely*? With the identity provider you *already pay for*? That's the Enterprise
plan, sir. Security is a luxury good now. Like a Rolex. For logging in.

You want an **audit log**, so you can know who deleted the Q3 folder? Enterprise. You want to know who *did* things to
*your* data, in *your* company? Believe it or not, Enterprise.

Here, it's on. It's always been on. It's on in the free tier, which is the only tier, which is free. If you have to pay
extra for a seatbelt, it's not a car. It's a ransom note with wheels. Charging extra for the audit log is the
software equivalent of selling you a smoke detector and then billing you per fire.

And before somebody from a pricing page emails me: yes, I know the audit log is "a compliance feature." So is the fire exit.
Nobody has ever pitched me the fire exit as an add-on. (Give them a quarter. They're workshopping it.)

---

## 🧾 Whose Data Is It? (Yours. The Answer Is Yours.)

Here's the deal and I'm only going to say it once, loudly, at 3 AM:

**If you run Hearth, the data is yours. Not mine. Not Fireball's. Not some vendor's. Yours.**

Hearth doesn't phone home. No telemetry, no "anonymous usage statistics," no license server, no account with us you
have to keep paying to keep alive. It runs on your box and talks to the outside world only through the connectors you
turn on. I can't see your stuff. I don't *want* to see your stuff. I have enough of my own stuff.

**It's your data. If anybody is going to sell it, it's going to be you.**

Not your vendor. Not their "trusted partners." Not their "we may use aggregated, de-identified insights to improve our
services." Not some Terms of Service that changes every spring in an email titled *"An update to our policies"* that
nobody has ever opened in the history of email. And definitely not me. I wrote the thing. I didn't move into it.

To be clear, I'm not saying they sell it. I'm saying **you shouldn't have to wonder.** The decision shouldn't live in
somebody else's boardroom, on somebody else's server, in somebody else's region, under somebody else's next funding
round. If you ever want to sell your own data, sell it. To who you want. For White Monster money. Keep the receipt in
your own Postgres, backed up by your own `hearthctl backup`, verified by your own `hearthctl verify`, sitting in your
own Garage.

That's exactly how we run it too: our Hearth, our boxes, our data. Same deal as yours. No exceptions for the guy who
wrote it.

Your company's work is not a "workspace" you're renting by the seat. It's your company. Own it.

---

## 📄 The PDF Tool (Adobe, Sit Down, and Take the E-Signature People With You)

Every company runs on PDFs the way a submarine runs on bad decisions: quietly, under pressure, and nobody remembers who
started it. The contract. The W-9. The lease. The thing the vendor swears they sent three times. Here is where all of it
goes in Hearth, and exactly what Hearth does with it, no more and no less.

- **Files opens PDFs right in the page.** Upload one and it stays a PDF, in the folder you put it in, under the same
  who-can-open-it rules as everything else. The viewer draws the pages with pdf.js bundled inside Hearth: zoom, fit to
  width, thumbnails, text search with every hit highlighted, rotate, print, download. Nothing is fetched from outside, so
  no third party's server finds out which contract you were reading at 11 PM on a Sunday.
- **Search reads inside them.** PDFs made by a word processor, a browser or a printer driver get their text indexed, so
  "where did we put the indemnity clause" has an answer that isn't "ask Linda." Scans are pictures of words, and Hearth
  says so out loud instead of pretending it can read your copier's handwriting.
- **PDF in, Document out.** Import a text PDF into Documents and Hearth works the paragraphs, headings, lists, bold and
  italics back out of the page, because a PDF has no paragraphs. It has words standing in places like guests at a
  wedding nobody planned. We seat them in lines. Pictures in the PDF don't come along for the ride.
- **Export to PDF.** Documents, Sheets and Slides all export to PDF, and Slides draws real text, not a screenshot of text
  wearing a trench coat. Daily reports download as PDFs with the photos and comments in them.
- **eSignature, free, and sealed.** Ask people to sign from the editor: up to 10 signers, 200 fields (signature,
  initials, name, text, date), a signing order, reminders, and a decline button for the ones with opinions. A signer
  needs no Hearth account, just a one-time link in an email. The document gets frozen and hashed first, so nobody can
  "just fix one thing" while it's out for signature. When the last person signs, you get the signed PDF with an audit
  page, sealed with a post-quantum signature (ML-DSA-87) that anyone can check at `/sign-verify`. Change one word, one
  signature or one line of the log and the seal fails. See [`docs/esignature.md`](docs/esignature.md).

Marking up a PDF, filling its forms and redacting it are not in the browser viewer, and I'm telling you that up front
because the last vendor who pretended otherwise is a big part of why I'm like this. That job belongs to
[Halyard](https://github.com/patrickryan01/halyard), the mail client, where the PDF tool is a full editor and signer.
The viewer here views. It views *fast*.

Zero seats. Zero envelopes. Zero modals asking if you'd like to "unlock" a PDF you uploaded yourself. Your signature page
costs what the electricity to show it costs, and I'm not going to bill you for the electricity either.

---

## 🪦 Them vs. Hearth

| | The Rent-Your-Own-Work Industrial Complex | Hearth |
|---|---|---|
| Single sign-on | "Enterprise" (vibes-based pricing) | On. Free. Obviously. |
| Audit log | "Enterprise" (see above, cry) | On. Free. Every assistant call too. |
| Seats | Buckets. Pitchers. Ghosts. | However many humans you actually have |
| Where your data lives | Their cloud, their region, their mood | Your box. Your disk. Your Garage. |
| Price-increase email | Annual tradition, like a colonoscopy | Impossible. Self-hosting is free, in the license. |
| "Smart" features | Add-on. Per seat. Per month. To summarize tasks *you wrote* | Bring your own assistant through the connector |
| "Contact Sales" | Yes, and they'll follow up. Forever. | I am the sales. I'm asleep. Or not. |
| Getting your data out | Export CSV and pray | It never left |
| Deployment | Not your problem (that's the problem) | One binary. Fight me. |
| Signing a PDF | An envelope. Billed per envelope. Like the Pony Express, but the horse is a subscription | Free. Up to 10 signers, 200 fields, sealed. I looked for the meter. There is no meter. |
| Opening a PDF you uploaded | "Upgrade to unlock" | It opens. It's your PDF. Wild. |
| "Open source" | On the banner. Check the infra folder. | Source included, one binary, a box you can kick |

---

## 🔥 What Your Monday Looks Like Now (Spoiler: It Doesn't Suck)

I got tired of apps that need a map. So the menu is one short column: Dashboard, Calendar right under it, Chat, Files, the
Knowledge base, Admin. Files has one **New** button and an **Import** beside it. That's the whole tour. Your new hire finds
everything on day one, and you stop being the human search engine.

- **Chat starts the meeting.** Open a channel, hit meet, and the people in it are in a video room on *your* server. Book a
  room for the weekly the same way. No third party watches your Tuesday.
- **Docs, Sheets and Slides that don't make you miss the other guys.** Pivot tables, filters, named ranges, comments,
  suggesting mode, citations, PDF and EPUB import, publish to the web, and a deck builder with animations and a master.
  Five people can type in the same file at once and nobody's words get eaten.
- **Menus where your hands go.** Docs, Sheets and Slides get a proper menu bar, a flat icon toolbar and right-click
  menus. Slides has a pen for presenting, more shapes and custom slide sizes. Docs has notes panels and your own dictionary.
- **One search bar that answers.** Find the task, the contact, the file, the message. Then ask it a *question* and it
  answers from your own documents with every source numbered. It cites. Your last intern did not.
- **Schedule & Time.** Build the week, publish shifts, run the clock, approve swaps, export to payroll. **My time** shows
  every human their own hours, so nobody walks into the office to ask what they worked.
- **The University.** Assign a course, the task shows up, finishing it closes the task and keeps the certificate. The
  Machine names whoever is late at 08:05. Shame, but automated.
- **A CRM that works end to end,** and **Departments** your admins shape however the company actually looks.
- **Hearth with Private AI.** Same Hearth, plus a model on your own GPU. Your prompts stay in the building.

Still free. Still one tier. Still the source, right here. Pull it, run it, break it, tell me.

---

## ✅ Status

**2.56.35. In production. Carrying a real company's work. Every goddamn day.**

A deployment behind single sign-on serving tasks, documents, messages, mail, contacts, companies, deals,
time off, time logging and daily reports, with an importer that moved the work off ClickUp and left the tree in
the shape the company *actually* has, not the shape a sidebar decided it should have. 1,110 Go files (tests included,
because I'm not a coward) over 145 migrations, against Postgres, OpenSearch and object storage.

`hearthctl` takes a backup, verifies the archive, puts it back, and rehearses the whole thing against a spare database,
so the recovery window is a number somebody *measured this quarter* rather than a paragraph somebody's marketing team
wrote. Your vendor has a "99.99% uptime" badge. I have a restore drill. One of those is a JPEG. The other one I run, on
purpose, because I've lost data before and I'll be goddamned if it happens again.

The version says it is depended on. It does not say it is finished. This is still one person's project and it still has
the edges of one. Those edges are sharp. I machined them myself.

---

## 🔌 Connectors (It Plays Well With Others. It Just Doesn't Pay Them.)

Owning your data doesn't mean living in a cave. Hearth talks to the world. It just doesn't move in with it.

- **🤖 Assistant connector (MCP).** Hearth serves one at `https://hearth.example.com/mcp` over streamable HTTP. Add it as
  a custom connector in your assistant, sign in as *yourself* through your own identity provider (OAuth, PKCE, no
  client secret, no token to paste), and every tool runs with *exactly* your rights on the website. Not more. Not some
  god-mode service account. You. Every call writes a log line: who, which client, which tool, how it went. See
  [`docs/assistant-connector.md`](docs/assistant-connector.md).
- **🦾 Agent tokens.** `hearth_agent_...` tokens for unattended automation, with their own identity and grants, made on
  the Agents page. Their writes can be suggestions, because I've met robots, and I've argued with one for 45 minutes.
- **🧩 REST API.** Documents, CRM (companies, contacts, deals, notes, calls) and time off under `/api/v1`, with bearer
  tokens minted on your account page. See [`docs/crm-api.md`](docs/crm-api.md).
- **🚪 Importers (the exit doors other apps forgot to build):**
  - ClickUp: `hearthctl import-clickup`, then `clickup-gap` for the stragglers, then `verify-clickup` to prove it.
    Every row written prints an `UNDO` line. See [`docs/clickup-gap.md`](docs/clickup-gap.md).
  - HubSpot: delta import, dry run by default. [`docs/hubspot-import.md`](docs/hubspot-import.md)
  - Zoho CRM: contacts export straight in. [`docs/zoho-contacts-import.md`](docs/zoho-contacts-import.md)
- **🔁 Sync:**
  - **Mautic**, both directions, every ten minutes. Hearth is the CRM, Mautic sends the email.
    [`docs/mautic-sync.md`](docs/mautic-sync.md)
  - **Google Workspace groups** follow Hearth teams and departments, not the other way around.
    [`docs/groups-sync.md`](docs/groups-sync.md)
  - **SCIM** for provisioning from your identity provider.
  - **EmberOps** (on Frappe), so accounting can invoice a real customer.
    [`docs/crm-sync.md`](docs/crm-sync.md), [`docs/emberops-backend.md`](docs/emberops-backend.md)
- **📬 Microsoft 365 and Google Workspace, read AND write.** Sign in with your tenant or your domain, then work in your
  own mailbox (the whole thing: open, send, reply, forward, archive, label), your calendar (both ways, with Meet and
  Teams links), your contacts (both ways, deletes included), and your files in OneDrive, SharePoint and Drive (upload,
  replace, rename, move, delete) without leaving Hearth. Every connector is on once the domain is connected and an admin can flip each off, every token is
  sealed, and every call is made as *you*, so nobody reads a colleague's mailbox through somebody else's login. It's a
  company tool, not a surveillance tool. [`docs/microsoft-365.md`](docs/microsoft-365.md),
  [`docs/google-workspace.md`](docs/google-workspace.md)
- **📣 Marketing, Forms and Social, in the app.** Write an email, build a campaign, cut a segment, make a form and read
  every answer, line up a post for the week. All of it reads AND writes, against the apps you already run, so your
  marketing doesn't live in four tabs and a prayer. Plus a Tools launcher that puts every other app one tap away.
  [`docs/areas.md`](docs/areas.md)
- **📱 Your server, your phone.** The installed app has a Hearth server address setting, so a self-hoster points it at their own box,
  gets it checked, signs in, and the phone remembers. [`docs/phone-app.md`](docs/phone-app.md)
- **📱 Push notifications** via plain Web Push. Hearth is an installable app. No extra service, no third-party push
  vendor reading your notifications. [`docs/push-notifications.md`](docs/push-notifications.md)

---

## 🪣 Storage: Garage. Not a Hyperscaler. Garage.

Your files go in **[Garage](https://garagehq.deuxfleurs.fr/)**, the S3-compatible object store that runs on your own
hardware, bundled with Hearth and on by default. Not a bucket in somebody's region. Not a bill that scales with your
anxiety. A store you run, on disks you can touch, that you can kick if it misbehaves.

- The Helm chart ships the `embernet-garage` chart, vendored, pinned by digest, so an upgrade needs no repo access. The
  app and the backup job read the **same** store, chosen by one setting (`s3.backend`), so they can never point at two
  different places and gaslight you during a restore.
- The Quadlet install runs Garage as its own rootless systemd service right next to Hearth. No root. No Docker.
- Hearth gets read and write on its one bucket. Not owner. It uploads and deletes objects and never manages buckets,
  because least privilege isn't an Enterprise feature either.
- Still on MinIO from an older install? It's supported for migration only: copy across with `hearthctl blob-migrate`, which checks
  every object byte for byte and never deletes a thing, then flip `s3.backend`
  ([`docs/storage/migrating.md`](docs/storage/migrating.md)). MinIO pulled its own images off its public registries in 2025,
  so a pod rescheduled onto a fresh node just... didn't start. That's why we don't build on things we don't control.
  **That's the whole point of this entire README.**
- Insist on a cloud bucket anyway? Any S3 API works in four settings (`endpoint`, `region`, `useSSL`, keys), and Azure Blob and
  Google Cloud Storage are built in too ([`docs/storage`](docs/storage/README.md)). It's your
  data. I'm not your dad. I just think you can do better.

---

## 🚀 Run It

### One Linux box (Podman + Quadlet)

```bash
cd deploy/quadlet
./install.sh https://hearth.example.com
```

Hearth, Postgres 17 and Garage, each a rootless systemd user service, all updating themselves from their registry.
Hearth's image is `ghcr.io/embernet-ai/hearth-community`, public, so no login or pull secret is needed.
Needs Podman 5+, systemd, curl and openssl. Run it again and it keeps every secret and volume it already made. It
doesn't rotate your passwords on a whim like some kind of SaaS.

### Kubernetes (Helm)

```bash
helm upgrade --install hearth deploy/charts/hearth -n hearth --create-namespace
```

The chart pulls the public image `ghcr.io/embernet-ai/hearth-community` with no pull secret. Postgres, OpenSearch and Garage come along for the ride. Read the header of
[`values.yaml`](deploy/charts/hearth/values.yaml) first for the Secret it expects (Postgres, S3 and OIDC credentials).
The chart doesn't generate its own credentials, because a chart that does either rotates them on every apply and kicks
everyone out, or needs a guard that silently does nothing. I've been that guy. Never again.

### From source

```bash
go build -o hearth ./cmd/hearth
HEARTH_PUBLIC_BASE_URL=https://hearth.example.com ./hearth
```

Go 1.26 or newer. The server is pure Go.

The interface is Astro and Svelte in `ui/`, and yes, building it means `npm ci`. **Once.** At build time. Then it gets
compiled to static files, embedded in the binary, and `node_modules` goes back in its cage where it belongs. It does
not ship. It does not run in production. It is not invited to the party. See [`ui/README.md`](ui/README.md).

---

## 📝 Daily Reports

Everyone files one report a day from **Daily reports** in the rail, or from the card on the dashboard: the day's text,
photos (the camera input opens the back camera on a phone), other files, and a comment, in one step. A person has at
most one report per day, in the office's time zone (America/New_York), enforced by a partial unique index (migration
00044). Deleting a report frees the day.

**Who can file.** Filing needs a department to file under. Migration 00044 adds `spaces.open_to_all` and creates one
"Daily reports" department per organisation with it set. A space with that flag counts as a department for every
account in the organisation, now and in future, with no per-person rows, so nobody is locked out of filing. It carries
the usual department meaning (`core.MemberSpaces`): you can open it and file into it, and you see only what is granted
to you, which is your own reports. Organisations that did not exist at migration time get the department made on first
use (`docs.EnsureReportSpace`). To change who reads a report, grant on the department a report is filed under.

**Reading.** The roll-up at `/reports/daily` filters by department (with everything beneath it), person and date range,
and shows only what the reader can already open. `/reports/daily.pdf` and `/documents/{id}/report.pdf` download the
roll-up or one report as a PDF with photos and comments, to save and email. There is no public link; nothing leaves
Hearth unless a person sends the file. *(Wild concept, I know. Data leaving only when a human decides it should.)*

---

## 🏎️ Why Rewrite It

The predecessor is a Rust fork of [`macro-inc/macro`](https://github.com/macro-inc/macro), archived read-only at
[`Fireball-Archive/hearth-rs`](https://github.com/Fireball-Archive/hearth-rs). It works, it runs on k3s, and it is
610,000 lines of Rust plus 572,000 lines of TypeScript across 27 pods wanting 24 to 32 GB. This project replaces it with
something one person can actually own. Owning things is the theme. Keep up.

| | Predecessor | Here |
|---|---|---|
| Image build | 1h32m | seconds |
| CI check | 36m8s | under a minute |
| Image size | 809 MB | 8.6 MB |
| Deployment | 27 pods, 6 datastores | 1 binary, Postgres, OpenSearch, Garage |
| Memory | 24 to 32 GB | target under 8 GB |

Real systems need real binaries, not 400 MB of `node_modules` and regret.

See [`PROVENANCE.md`](PROVENANCE.md) for the relationship between the two, which matters legally as well as
practically: this is an independent implementation, not a port.

### 🪤 "Open Source," My Fucking Ass

Let me tell you about the thing Hearth replaced. It's a fork of [`macro-inc/macro`](https://github.com/macro-inc/macro),
and I'll say this for it: it's a hell of a product, and I'd like to thank it for its service. Now let me read you its
README, which I did, the day I cloned it. It calls itself fully open source, not "open core," under the AGPLv3.
Gorgeous. Frame it. Put it on a banner.

Then I opened `infra/`. The first paragraph of its infra README says the folder is Pulumi for "all of Macro's AWS
infrastructure." All of it. The live editing in its own README leans on Cloudflare durable objects. The stacks folder has a
FusionAuth stack for sign-in, a Kafka cluster, and a Doppler project for the secrets, and `services/` holds 54 directories,
at which point I stopped counting and started lighting the incense. (All of that is in their public repo as of
2026-12-25. I read it myself. You can too.) Meanwhile the first option in their own dev guide for running it is "run the
frontend against hosted services."

That's "open source" the way a timeshare is "owning a condo." Sure, you can read every line. You can read every line of a
menu, too, and it doesn't put the kitchen in your building. My fork came out of that thing, and what it needed to run
right was other people's infrastructure, rented by somebody, forever, with a bill that grew when I wasn't looking. So I
replaced it with one binary, Postgres, OpenSearch and a Garage you can kick. Nobody's cloud. Nobody's durable object. Nobody
named Doppler holding my secrets like a hostage negotiator. Open source my fucking ass dude. Mine is source included, it
runs on your own box, and the only thing it rents is the electricity.

---

## ⚖️ Licence

**EmberNet Source License Agreement 1.0.**

Self-hosting Hearth for your own organization is free. Not a trial, not a tier, free. The source is right here to read, change and share under the license.

What you can't do is run it as a service for other people, copy it by taking it apart, or rebuild it from a clean-room description of how it behaves. That's the deal that lets me keep shipping it. Hosting it for others needs a license from us: legal@fireballz.ai.

Versions released before 2026-12-18 stay under the AGPLv3 they shipped with.

---

## 🛠️ Where Development Happens

Here. Issues and pull requests go to this repository, and releases are cut from it: a version tag builds the container
image and publishes the Helm chart. The earlier private repository, `hearth-original`, holds the full history up to the
public release and is kept as an archive.

---

**TL;DR**: Your company's work is yours. Stop renting it back by the seat. Stop paying a "security tax" to log in. Stop
buying pitchers of seats for ghosts. Run one binary, put your files in your own Garage, plug in whatever connectors you
want, and if anybody ever sells your data, make sure it's you.

*Last updated: 3 AM, obviously. Between a White Monster and a release tag.*

*P.S. If you work at one of the companies above and you read this whole thing: no hard feelings. Actually, a LOT of
hard feelings. I've been holding them since your last price increase. Come self-host with us anyway. It's warm by the
fire, there's a White Monster in the fridge, and nobody here will ever, ever send you a "huddle."*

*P.P.S. Yes, the PDF tool is free. Adobe, I'll be in the lobby. I brought my own chair, and a pen, because a pen has never
once asked me to log in.*

---

Built by [Fireball Industries](https://fireballindustries.com). Operated on [EmberNet](https://embernet.ai).

&copy; 2026 Fireball Industries
