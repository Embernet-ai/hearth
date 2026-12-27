# Hearth release checklist

Written from how Hearth is actually built and deployed, and from IRON's checklist as the closest Go service. Follow it in order and read each result back from the system. A green run proves the workflow ran, not that the thing serves.

## 1. Before the tag

1. `main` is the commit you mean to release, CI is green on it, and the Publish run for that commit (the `sha-` image) is green.
2. The version is the same in every place: `deploy/charts/hearth/Chart.yaml` `version`, `appVersion` and its image annotation, `deploy/charts/hearth/values.yaml` `image.tag`, and `deploy/charts/hearth-private-ai/Chart.yaml` `version`, `appVersion`, its image annotation and the `hearth` dependency version. `grep -rn <old version> deploy/` prints nothing once the bump is done.
3. A new migration is in `migrations/` with the next number, and nothing else has taken it.

## 2. The tag, and the image

Only the lead pushes it: `git tag -a vX.Y.Z -m "Hearth X.Y.Z"` then `git push origin vX.Y.Z`.

**The tag publishes the public image.** The Image build workflow (`publish.yml`) runs on the tag, builds `linux/amd64`, and pushes `ghcr.io/embernet-ai/hearth-community:X.Y.Z`, `:sha-<short>`, and `:stable` when the tag is the newest, with the run's own `GITHUB_TOKEN`. Its last step reads the version back with no credentials and fails the run if the package is not anonymously pullable. Self-hosters pull this image with no pull secret.

**The chart publishes after the image, not beside it.** `chart-publish.yml` runs when the Image build for the tag has finished and passed (a `workflow_run` on it), so the chart reaches the index only once `hearth-community:X.Y.Z` is on the registry. Anything that follows the index, such as a Fleet HelmOp on `<3.0.0` or a self-hoster's `helm upgrade`, takes a chart the moment it is listed. The run signs both charts for the App Store (`tools/storesign`, the secret `STORE_SIGNING_KEY`) and publishes each `.sig` beside its archive in the same push, so the Store installs a release the moment it is listed. The last step of that run reads the public `index.yaml` and both chart packages for the new version, waits a bounded time, asks GitHub for a Pages rebuild if they are not served, reads again, and fails the run if they still are not (Pages timed out syncing v2.46.0). Read the order back after the tag: the "Publish Helm chart" run for the tag starts after the "Image build" run for the tag ends.

Our own cluster runs a different image, the private `ghcr.io/embernet-ai/hearth` (it carries the Fireball Hub module). That one is still published by `relay.yml` in `Embernet-ai/hearth-original`, and the lead dispatches it after the tag:

```sh
gh workflow run relay.yml -R Embernet-ai/hearth-original -f tag=vX.Y.Z
gh run watch -R Embernet-ai/hearth-original $(gh run list -R Embernet-ai/hearth-original --workflow relay.yml --limit 1 --json databaseId -q '.[0].databaseId')
```

It builds `linux/amd64` only and pushes `:X.Y.Z`, `:sha-<short>`, and `:stable` when the tag is the newest. The multi-arch image (adding `linux/arm64` and the qemu step) is one small bump release behind it, after the amd64 release is live and reads stable. A slow schedule in the same workflow builds any release tag that has no image, as a safety net, not as the way to publish.

**Before any roll of our cluster, read the tag back from the registry**, so a roll never points a Deployment at an image that does not exist (2.23.1 was rolled before its image was published, and the roll failed on a pull, leaving the old pod serving):

```sh
gh api "/orgs/Embernet-ai/packages/container/hearth/versions?per_page=100" --jq '.[].metadata.container.tags[]' | grep -x X.Y.Z
```

No line printed means no image yet. Do not run `helm upgrade` until it prints the version. The auto-upgrade CronJob (`deploy/charts/hearth/templates/autoupgrade.yaml`) makes the same check for itself and waits.

## 3. The GitHub release

Right after the tag, write the release on this repository, from the tag's own note, and let it be Latest: `gh release create vX.Y.Z --verify-tag --title "vX.Y.Z" --notes-file <(git tag -l --format='%(contents)' vX.Y.Z)`. Then read `gh api repos/Embernet-ai/hearth/releases/latest --jq .html_url` and check it names the version you just tagged. A tag with no release leaves the releases page behind the code, which is how v2.22.3 through v2.22.10 went unannounced.

## 4. Deploy (Helm, never a patch of the Deployment)

1. Copy `deploy/charts/hearth` to the cluster and read the live release: `helm -n hearth get manifest hearth`.
2. Server-side dry run with the new tag: `helm upgrade hearth ./hearth --reset-then-reuse-values --set image.repository=ghcr.io/embernet-ai/hearth --set image.tag=X.Y.Z --dry-run=server`, and diff the manifest against the live one. Only version labels, the image tag, and `HEARTH_VERSION` should change, plus anything the release meant to add.
3. `helm upgrade hearth ./hearth --reset-then-reuse-values --set image.repository=ghcr.io/embernet-ai/hearth --set image.tag=X.Y.Z --timeout 8m --wait`.

## 5. Read it back

1. The pod log shows the schema migration (`schema migrated`, from and to) and `listening`.
2. `/healthz` reports the release revision and `profile: release`.
3. The things the release changed, read on the live system: counts, the page, the job's report. Not a status word.
4. The CronJobs (`hearth-backup`, `hearth-crm-sync` when `crmSync.enabled`, and `hearth-groups-sync` when `groupsSync.enabled`) are listed with the new image on their next run.
5. The auto-upgrade CronJob's ConfigMap matches the tag: `kubectl -n hearth get cm hearth-autoupgrade -o jsonpath='{.data.upgrade\.sh}' | diff - deploy/charts/hearth/files/autoupgrade.sh` prints nothing. It ships in the chart, so a `helm upgrade` carries it; nothing is applied by hand.
Anything a one-off Job left behind is deleted, with its cause named if it failed.

## 6. The phone app (`android/`, package `ai.embernet.hearth`)

The phone app rides Hearth's own release line. A server release that changes anything the app calls (`/app/*`, `/calendar.json`, the chat, time, approvals, search or CRM routes it uses) ships with the matching app change in the same tag, never one without the other (the web-parity rule). A bundle is built and handed over signed; it goes to Play, the Galaxy Store and Amazon only when Patrick says so.

1. `android/app/build.gradle.kts` `hearthVersionName` is this tag's version and `hearthVersionCode` is above the code the last bundle used (Play refuses a bundle whose code is not higher).
2. `gradle -p android clean assembleDebug testDebugUnitTest lintDebug` is green on `main`, run on a house node with `secrets/access/hearth-android-build.sh` (it binds the Go half of the PDF tools, `android/pdfcore`, into `android/app/libs/pdfcore.aar` with gomobile and checks out halyard at `android/HALYARD_SHA` for its `:pdftools` module). A new halyard release of the PDF module is taken by changing that sha and `android/pdfcore/go.mod` together.
3. Parity with the web app: every feature the web app has that this release touches has its phone side in the same release, or this step names the bead that carries it. Check the web rail (Dashboard, Calendar, Chat, Tasks, Forms, Schedule and Time, Files, Meetings, People, Search, CRM) against the app's tabs. No Documents, Sheets or Slides editors on the phone (Patrick 2026-12-19).
4. The proof ran on a real emulator against a lab Hearth built from this commit (`secrets/access/hearth-branch-lab.sh`, `hearth-app-rig.sh`) with proof users: sign-in through the browser returns to the app, clock in and out with a location, the calendar, chat both ways, hours submitted and decided, a notification arrives from the own stream with the app closed, and Sign out in Hearth's notification settings ends the phone. Screens at phone, 7 inch and 10 inch tablet sizes go under `work/out/hearth/evidence/<date>/mobile-native/` in the codex.
5. The release bundle (`bundleRelease`, R8) is signed with the upload key held in the codex (`secrets/hearth-android/`) and the Actions secrets; the certificate fingerprint read back from the bundle equals the one in that folder.
6. Store text, privacy and Data safety answers are current in `android/store/`, and the browser prompts for Play, the Galaxy Store and Amazon in the codex (`work/out/apps/BROWSER-TODO-PROMPT-*.md`) name this version.
7. The lead posts "ready to tag" with the commit, the run link, the bundle's sha256 and the fingerprint.
