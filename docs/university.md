# EmberNet University

Training is taught on a learning platform and assigned in Hearth. The platform is Frappe LMS inside EmberOps: it holds the courses, lessons, video, quizzes and certificates. Hearth holds who was assigned what and by when.

## What a person sees

A task in their list with the due date, named "Training: <course>", and a University page in the rail. The task closes by itself when they finish the course, and the course is one click away from it.

## Who can assign

Anyone in `university.assigners` (emails, set in the chart) and anyone an assigner names on the University page. The last assigner cannot be removed.

## How it connects

1. An assigner picks a course, the people and a due date on the University page.
2. Hearth makes a task for each person, assigns it to them (that rings their bell, and the due sweeps chase it), and enrolls them on the platform with `emberops_lms_integration.api.enroll_user`.
3. A platform that is down for a minute loses nothing: the enrollment waits with its reason and the next poll retries it.
4. When the person finishes, the platform posts a signed message to `POST /api/university/completed` (HMAC-SHA256 of the body in `X-University-Signature`). Every five minutes Hearth also asks the platform who has finished (`enrollment_status`), so a lost message costs minutes. Either way the task is marked done and the certificate is recorded.
5. The Machine names anyone past due each morning (the "Overdue training" job, 08:05 on working days). A morning when nobody is late posts nothing.

## Required security training

The course `security-awareness-and-cui-handling` is owed by every active staff member (not a suspended account, a guest, a contractor or an automation account). It is on whenever the University is.

* Every day at 12:00 America/New_York (The Machine's "Security training roster" job, seven days a week, so it follows daylight saving), each person who has not finished it gets an Alert with the course link. Somebody who has finished is never pinged, and what Hearth has recorded as finished stays finished even if the platform forgets.
* The same run posts the roster in The Machine's channel, opening with Patrick's words ("The following are not Hard Targets. Fix yourselves. Complete the CyberSecurity Training it is Mandatory."), then names and counts and keeps a snapshot for the day in `training_snapshots`, so the history stays. It posts nothing when nobody owes the course.
* When somebody finishes it, they get an Alert, and The Machine's channel gets the same message: "<Full Name> is a Hard Target™. Congratulations on completing the training. Red Team approved. Patrick thanks you personally for completing this arduous task." It goes out once per person. The first time Hearth looks at the course for an org, everyone who has already finished is recorded as the baseline and gets nothing.

## Settings

| Chart value | Environment | What it is |
|---|---|---|
| `university.url` | `HEARTH_UNIVERSITY_URL` | The EmberOps site the platform runs on. Setting it turns the University on. |
| `university.publicUrl` | `HEARTH_UNIVERSITY_PUBLIC_URL` | Where people open the courses. |
| `university.assigners` | `HEARTH_UNIVERSITY_ASSIGNERS` | Emails that may always assign. |
| `university.secretName` | `HEARTH_UNIVERSITY_CLIENT_ID`, `_CLIENT_SECRET` | The Vord service client. It needs the LMS Manager role in EmberOps. |
| `university.webhookSecretName` | `HEARTH_UNIVERSITY_WEBHOOK_SECRET` | The secret the platform signs its completion messages with. The same value is `university.webhook_secret` in the EmberOps site's `site_config.json`. |
