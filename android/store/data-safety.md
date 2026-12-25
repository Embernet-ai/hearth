# Hearth for Android: permissions, privacy and Data safety answers

Read from the app's code (`android/app/src/main/java/ai/embernet/hearth/`) and manifest. Every transfer is over TLS to the Hearth server the person typed (their company's own); the app has no analytics, no ads, no push company and no Google services. Third party code that runs in the app: OkHttp, the LiveKit mobile SDK (meetings, includes WebRTC) and AndroidX; none of them sends anything anywhere but the person's own Hearth and its meeting server.

## Permissions and why

| Permission | Why |
|---|---|
| INTERNET, ACCESS_NETWORK_STATE | Reach the person's Hearth and notice when the network returns. |
| POST_NOTIFICATIONS | Show Hearth's notifications. |
| FOREGROUND_SERVICE, FOREGROUND_SERVICE_DATA_SYNC | Keep Hearth's own notification connection open (a quiet "Hearth is connected for notifications" line), because the app uses no push company. |
| WAKE_LOCK | Hold the phone awake for the moment it takes to show one notification. |
| RECEIVE_BOOT_COMPLETED | Reconnect the notification stream after a restart or an update. |
| REQUEST_IGNORE_BATTERY_OPTIMIZATIONS | Ask once to let Hearth stay connected, because an app Android puts to sleep misses notifications. |
| ACCESS_FINE_LOCATION, ACCESS_COARSE_LOCATION | The place of a clock in or clock out punch, checked against the work location's geofence. Read only at the moment of the punch, while the app is open; never in the background and never stored on the phone. |
| CAMERA | Photos attached to a job, scanning a document, and video in a meeting. |
| RECORD_AUDIO, MODIFY_AUDIO_SETTINGS | Audio in a meeting or a call. |
| FOREGROUND_SERVICE_MEDIA_PROJECTION | Share your screen into a huddle, call or meeting. Android shows its own prompt and a sharing notice each time, and sharing stops when the person stops it. |

No contacts, SMS, call log, storage or accessibility permission. Files are added through Android's own picker.

## Data safety form

Data is encrypted in transit: yes. Users can request deletion: yes, by asking their company's Hearth administrator (the data is on the company's server, not Fireball's). Data sold: no. Used for ads: no. Shared with third parties: no.

Collected, all for app functionality, all linked to the person's account on their own Hearth:

| Play category | What | Where it goes |
|---|---|---|
| Personal info: Name, Email address | the person's account | their company's Hearth |
| Location: Precise location | the place of a clock in or out punch, at the moment of the punch | their company's Hearth |
| Photos and videos | photos attached to a job; video in a meeting; your screen when you choose to share it | their company's Hearth and its meeting server |
| Audio: Voice or sound recordings | meeting and call audio in transit (stored only if the meeting is recorded by its host) | their company's meeting server |
| Files and docs | PDFs opened, signed, scanned and saved to Hearth Files | their company's Hearth |
| Messages: Other in-app messages | chat | their company's Hearth |
| App activity | hours, tasks, notes, time off | their company's Hearth |

## App access for review

The app needs an account on a Hearth server. Review access: a standing Hearth reviewer tenant arranged with helpdesk@fireballz.ai (never an invented login).

## Content rating

Business communication and field work. No violence, sexual content, profanity, drugs or gambling. Chat is between members of one company. Audience 18 and over.
