# Video meetings

Hearth starts and joins video meetings on your own LiveKit server, the Video meetings app in the Store. Video, voice and screen share run
between each person's browser and your server. Hearth keeps who started what and signs the short token a browser joins with.

## Start and join

- **Meetings** in the left rail lists what is going on now and what ended recently. Type what it is about and press **Start meeting**.
- **Meeting** beside an event on the calendar starts the event's meeting. A second person pressing it joins the first one's room.
- A meeting started from a chat room is joined only by the room's people.
- The person who starts a meeting is its host: they record it, stop the recording and end it for everybody.

## Recording

**Record** sends the room to the recorder in the Video meetings app, which writes one MP4 to your storage (Garage) under
`hearth/<org>/<room>.mp4`. The file name shows on the meeting's row in Recent. Starting a recording is written to the audit log.

## Dial in

When the app has the phone bridge on and `HEARTH_LIVEKIT_DIALIN` names the number, each meeting gets a six digit PIN. A caller on a SIP
trunk (Rung or any carrier) keys the PIN and lands in the room. The number and PIN show inside the meeting.

## Set up

Install **Video meetings** from the Store in the same namespace as Hearth. The Hearth chart finds it by its app label and sets
`HEARTH_LIVEKIT_URL` (what browsers join, wss), `HEARTH_LIVEKIT_API_URL` (what Hearth calls), and the key pair from the app's Secret.
Without them the Meetings page says meetings are not set up.

## For developers

`internal/meetings` is the service. `token.go` mints and checks the HS256 join token; `client.go` speaks the server's Twirp API
(recording through egress, the dial-in rule). The Content-Security-Policy names the meetings server's origin for `connect-src` only.
The tests that need Postgres run with `TEST_DATABASE_URL`.

## Mobile

The phone and tablet apps join the same meeting with the LiveKit mobile SDK from `GET /meetings/<id>` data (`Meet.Join.URL`,
`Meet.Join.Token`). Notes for the mobile crew are in the codex, work/notes/2026-12-19-hearthcomms-mobile-notes.md.
