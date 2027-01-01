// Command hearthctl is the operator's side of Hearth: back it up, check a
// backup, put one back, and rehearse the whole thing against a spare database.
//
// A separate binary from the server on purpose. The server's job is to serve,
// and a restore that runs inside it is a restore that competes with live
// traffic for the pool it is emptying. This one runs as a CronJob, as a Job, or
// from a laptop, and it takes its configuration from the same environment
// variables the server does so there is no second thing to keep in step.
//
//	hearthctl backup   -out /backups/hearth-2026-08-13.tar
//	hearthctl verify   -in  /backups/hearth-2026-08-13.tar
//	hearthctl restore  -in  /backups/hearth-2026-08-13.tar
//	hearthctl drill    -to  postgres://... -bucket hearth-drill
//
// The drill is the one that matters. A backup that has never been restored is
// not a backup, and the number that decides whether a bad morning is survivable
// is how long the restore takes, which this prints.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Embernet-ai/hearth/internal/backup"
	"github.com/Embernet-ai/hearth/internal/platform/blob"
	"github.com/Embernet-ai/hearth/internal/platform/buildinfo"
	"github.com/Embernet-ai/hearth/internal/platform/config"
	"github.com/Embernet-ai/hearth/internal/platform/pg"
)

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}
	ctx, stop := signal.NotifyContext(context.Background(),
		os.Interrupt, syscall.SIGTERM)
	defer stop()

	var err error
	switch os.Args[1] {
	case "backup":
		err = runBackup(ctx, os.Args[2:])
	case "verify":
		err = runVerify(ctx, os.Args[2:])
	case "restore":
		err = runRestore(ctx, os.Args[2:])
	case "bind":
		err = runBind(ctx, os.Args[2:])
	case "nightly":
		err = runNightly(ctx, os.Args[2:])
	case "drill":
		err = runDrill(ctx, os.Args[2:])
	case "import-clickup":
		err = runImportClickUp(ctx, os.Args[2:])
	case "verify-clickup":
		err = runVerifyClickUp(ctx, os.Args[2:])
	case "remap-org":
		err = runRemapOrg(ctx, os.Args[2:])
	case "sync-teams":
		err = runSyncTeams(ctx, os.Args[2:])
	case "service-history":
		err = runServiceHistory(ctx, os.Args[2:])
	case "reassign":
		err = runReassign(ctx, os.Args[2:])
	case "clickup-gap":
		err = runClickUpGap(ctx, os.Args[2:])
	case "clickup-crm":
		err = runClickUpCRM(ctx, os.Args[2:])
	case "crm-sync":
		err = runCRMSync(ctx, os.Args[2:])
	case "crm-types-backfill":
		err = runCRMTypesBackfill(ctx, os.Args[2:])
	case "mautic-sync":
		err = runMauticSync(ctx, os.Args[2:])
	case "crm-delete":
		err = runCRMDelete(ctx, os.Args[2:])
	case "doc-delete":
		err = runDocDelete(ctx, os.Args[2:])
	case "space-remove":
		err = runSpaceRemove(ctx, os.Args[2:])
	case "space-create":
		err = runSpaceCreate(ctx, os.Args[2:])
	case "capability":
		err = runCapability(ctx, os.Args[2:])
	case "university-unassign":
		err = runUniversityUnassign(ctx, os.Args[2:])
	case "space-people":
		err = runSpacePeople(ctx, os.Args[2:])
	case "space-move":
		err = runSpaceMove(ctx, os.Args[2:])
	case "hubspot-import":
		err = runHubSpotImport(ctx, os.Args[2:])
	case "zoho-contacts-import":
		err = runZohoContactsImport(ctx, os.Args[2:])
	case "daily-report":
		err = runDailyReport(ctx, os.Args[2:])
	case "time-import":
		err = runTimeImport(ctx, os.Args[2:])
	case "time-remove":
		err = runTimeRemove(ctx, os.Args[2:])
	case "time-approve":
		err = runTimeApprove(ctx, os.Args[2:])
	case "blocklist":
		err = runBlocklist(ctx, os.Args[2:])
	case "service-token":
		err = runServiceToken(ctx, os.Args[2:])
	case "service-token-revoke":
		err = runServiceTokenRevoke(ctx, os.Args[2:])
	case "person-time":
		err = runPersonTime(ctx, os.Args[2:])
	case "person-document":
		err = runPersonDocument(ctx, os.Args[2:])
	case "file-import":
		err = runFileImport(ctx, os.Args[2:])
	case "university-assign":
		err = runUniversityAssign(ctx, os.Args[2:])
	case "report-space":
		err = runReportSpace(ctx, os.Args[2:])
	case "university-due":
		err = runUniversityDue(ctx, os.Args[2:])
	case "person-suspend":
		err = runPersonSuspend(ctx, os.Args[2:])
	case "team-add":
		err = runTeamAdd(ctx, os.Args[2:])
	case "team-remove":
		err = runTeamRemove(ctx, os.Args[2:])
	case "person-merge":
		err = runPersonMerge(ctx, os.Args[2:])
	case "task-comment":
		err = runTaskComment(ctx, os.Args[2:])
	case "task-create":
		err = runTaskCreate(ctx, os.Args[2:])
	case "task-update":
		err = runTaskUpdate(ctx, os.Args[2:])
	case "crm-dedupe":
		err = runCRMDedupe(ctx, os.Args[2:])
	case "crm-archive":
		err = runCRMArchive(ctx, os.Args[2:])
	case "calendar-view":
		err = runCalendarView(ctx, os.Args[2:])
	case "reminder-view":
		err = runReminderView(ctx, os.Args[2:])
	case "channel-remove":
		err = runChannelRemove(ctx, os.Args[2:])
	case "message-remove":
		err = runMessageRemove(ctx, os.Args[2:])
	case "person-holiday":
		err = runPersonHoliday(ctx, os.Args[2:])
	case "person-reviewer":
		err = runPersonReviewer(ctx, os.Args[2:])
	case "groups-sync":
		err = runGroupsSync(ctx, os.Args[2:])
	case "ooo-sync":
		err = runOOOSync(ctx, os.Args[2:])
	case "blob-migrate":
		err = runBlobMigrate(ctx, os.Args[2:])
	case "emberops-migrate":
		err = runEmberOPSMigrate(ctx, os.Args[2:])
	case "kb-move":
		err = runKBMove(ctx, os.Args[2:])
	case "ops-move":
		err = runOpsMove(ctx, os.Args[2:])
	case "org-reshape":
		err = runOrgReshape(ctx, os.Args[2:])
	case "-h", "--help", "help":
		usage()
		return
	default:
		fmt.Fprintf(os.Stderr, "hearthctl: %q is not a command\n\n", os.Args[1])
		usage()
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "hearthctl: "+err.Error())
		os.Exit(1)
	}
}

func usage() {
	fmt.Fprint(os.Stderr, `hearthctl takes Hearth away and puts it back.

  backup  -out FILE          write Postgres and the object store into one archive
  nightly -dir DIR [-keep N] the scheduled version: stamp, verify, and prune
  verify  -in FILE           read an archive back and check it against its manifest
  restore -in FILE           put an archive into an empty, migrated deployment
  drill   -to DSN -bucket B  back up, restore into a spare, compare, and time it
  service-history -under NAME -out DIR  one PDF per customer and one CSV, read only
  clickup-gap snapshot|apply  read ClickUp and add what Hearth is missing, additively
  clickup-crm snapshot|plan|apply  bring ClickUp's customers, contacts, deals, sites and docs into the CRM and docs, matched to what is there
  crm-sync [-write]           send the CRM to EmberOps as Customers, Suppliers and Contacts (dry run by default)
  crm-types-backfill [-write|-verify]  mark the companies EmberOps holds as Customers and Suppliers with their relationship types (dry run by default)
  mautic-sync [-write]        send contacts to Mautic and bring its activity and opt-outs back (dry run by default)
  doc-delete -source S -ids A,B [-go]  remove documents that carry a reference from S (checks first, nothing deleted without -go)
  space-create -as ADMIN -name N [-kind project] [-parent ID] [-agent HANDLE] [-team NAME]  make a space (or find it) and share it with a service and a team
  space-people -as ADMIN -space ID [-manager EMAILS] [-member EMAILS]  put people in charge of a department, or add them to it, keeping what they hold
  capability -as ADMIN -person EMAIL -grant CAP | -revoke CAP  grant or take back a capability the way the Admin page does
  university-unassign -as ASSIGNER -person EMAIL -course SLUG  take back an open assignment and archive its task
  space-move -as ADMIN -space ID -parent ID [-agent HANDLE] [-team NAME]  move a space inside another and share it with a service and a team
  space-remove -space ID [-go]         cancel the open tasks in a space, take every item out of it, remove the space (nothing changes without -go)
  zoho-contacts-import -file X.xlsx -url U -owner ID [-dry-run]  add a Zoho Contacts export to the CRM through the API
  hubspot-import [-apply] [-since T]  bring what changed in HubSpot since the last import into the CRM (dry run by default)
  reassign -csv PLAN [-apply -reverse-out FILE]  put work on its assignees from a plan
  daily-report -as EMAIL (-date D [-file F] | -dir DIR) [-apply] [-append]  file a past day's report as that person, or add to one already filed (dry run by default)
  time-import -as EMAIL -file F.csv [-apply]  put a person's past time in as reconstructed entries, once (dry run by default)
  blocklist -as ADMIN list|add|remove ...                                   the block list of people and companies nobody contacts, as a named admin, audited like the page
  service-token-revoke -as ADMIN -name NAME [-retire]   revoke every live token of a service made by service-token, audited, prints the count
  service-token -as ADMIN -name NAME [-team Sales] [-scope write|read] [-days N] -out FILE  make a service its own agent principal on a team with an API token (write by default, -scope read for read only)
  person-time -as ADMIN -person EMAIL [-approver EMAIL|none] [-auto-approve on|off [-since YYYY-MM-DD]]  set who signs off a person's time, and whether it approves itself (and from which day)
  time-remove -as EMAIL -file IDS -reason WHY [-apply]  remove time entries as a super admin, audited, dry run by default
  time-approve -person EMAIL -reason WHY [-apply] [-limit N]  approve a salaried person's waiting time by their auto-approve, audited, dry run by default
  person-document -as ADMIN -person EMAIL -name NAME -file PATH [-description D] [-expires YYYY-MM-DD] [-apply]  file a PDF as a document on a person's profile (certification, training certificate), audited, dry run by default
  file-import -as ADMIN -person EMAIL -space "Parent / Child" -file PATH -reason WHY [-title T] [-apply]  put any file into Hearth as that person's own in a department (Word, Excel, PowerPoint and PDF open in their editors, anything else is kept whole), audited with who ran it and why, dry run by default
  university-assign -as ASSIGNER -person EMAIL[,EMAIL] -course SLUG [-due YYYY-MM-DD] [-apply]  assign a University course from that assigner (a task with the due date, a bell, and the enrollment), dry run by default
  report-space -as ADMIN -person EMAIL[,EMAIL] -space "Parent / Child" [-apply]  set the department a person's daily reports file into (audited), dry run by default
  university-due -as ASSIGNER -person EMAIL[,EMAIL] -course SLUG -due YYYY-MM-DD [-apply]  move the due date of training already assigned (the assignment and its task, with an Alert to the person), dry run by default
  person-suspend -as ADMIN -email A,B -reason WHY [-apply]  suspend accounts (off their teams, sessions ended), audited, dry run by default
  team-add -as ADMIN -team NAME -email A,B [-apply]  put people on a team, audited like the Teams page, dry run by default
  team-remove -as ADMIN -team NAME -email A,B [-apply]  take people off a team, audited, dry run by default
  person-merge -as ADMIN -from ID -into ID -reason WHY [-apply]  move everything one account holds onto another and suspend the emptied one, audited, dry run by default
  task-create -as EMAIL -title T -body TEXT|-body-file F -assignee EMAIL [-space "Parent / Child"] [-priority N] [-due D] [-apply]  make a task as that person, assigned and in a department, read back (dry run by default)
  task-update -as EMAIL -ids A,B -note TEXT [-close] [-apply]  add a dated note to tasks as that person, optionally set them done (dry run by default)
  task-comment -as EMAIL -ids A,B -body TEXT [-apply]  post a real comment on tasks as that person (dry run by default)
  crm-dedupe -as EMAIL [-type contact|company|both] [-apply [-limit N]]  fold duplicate contacts and companies through the Duplicates page's merge, the most complete record kept (plan only by default)
  crm-archive -as EMAIL -contact ID [-company ID] [-deal ID] [-restore] [-apply]  archive records with that person's own access, optionally restoring each after (dry run by default)
  calendar-view -as EMAIL [-from D] [-to D] [-kind event]  list what a person's Calendar page shows for a window, read only
  reminder-view [-back M] [-ahead M] [-as EMAIL]  list what the reminders job reads from the event store for a window, with what it dropped and why, read only
  channel-remove -as ADMIN -channel ID -reason WHY [-apply]  archive a channel so it is in no list, audited, dry run by default
  message-remove -as ADMIN -author EMAIL -reason WHY [-apply]  remove every message a person wrote, the product's own soft delete, audited, dry run by default
  person-holiday -as ADMIN -set PERSON:CC,PERSON:CC... [-apply]  set Based in (US, MX or AR, empty clears) through the audited admin path, dry run by default
  person-reviewer [-as ADMIN] -person EMAIL on|off [-apply]  mark an account as a store reviewer's (no locations, no company-wide channels, no company meetings, only what it was put in) or clear it, audited, dry run by default
  ooo-sync [-domain D]               read each person's Google out-of-office (Calendar and Gmail) so they owe no daily report while out
  groups-sync -config FILE [-apply]  make Google Workspace group members follow Hearth teams and departments (dry run by default)
  blob-migrate [-apply]  copy every object from the store in HEARTH_SRC_* into the configured one and prove it (dry run by default, see docs/storage/migrating.md)
  kb-move [--dry-run|--limit N|--verify]  move the wiki pages into EmberOps' knowledge base (Help Articles)
  org-reshape [--dry-run|--verify]  put the departments in the Executive shape: moves, merges and archives, counts before and after
  ops-move [--dry-run|--limit N|--verify]  move work orders' and assets' comments, files and versions to EmberOps and record where each landed
  emberops-migrate [--dry-run]  copy Postgres data into EmberOps (see docs/emberops-backend.md)

Configuration comes from the same environment the server reads:
HEARTH_DATABASE_URL and the object store settings (HEARTH_STORAGE_BACKEND,
HEARTH_STORAGE_BUCKET, and HEARTH_S3_*, HEARTH_AZURE_* or HEARTH_GCS_* for the
backend in use; see docs/storage/).
`)
}

// open connects to whatever the environment points at.
func open(ctx context.Context, dsn, bucket string) (*pg.Pools, *blob.Store, error) {
	cfg, err := config.Load()
	if err != nil {
		return nil, nil, err
	}
	if dsn == "" {
		dsn = cfg.DatabaseURL
	}
	if bucket == "" {
		bucket = cfg.S3Bucket
	}

	pools, err := pg.Open(ctx, pg.DefaultOptions(dsn))
	if err != nil {
		return nil, nil, fmt.Errorf("connect to postgres: %w", err)
	}
	bc := cfg.Blob()
	bc.Bucket = bucket
	store, err := blob.Open(ctx, bc)
	if err != nil {
		pools.Close()
		return nil, nil, fmt.Errorf("connect to the object store: %w", err)
	}
	return pools, store, nil
}

func runBackup(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("backup", flag.ExitOnError)
	out := fs.String("out", "", "where to write the archive, or - for standard output")
	_ = fs.Parse(args)
	if *out == "" {
		return errors.New("backup needs -out")
	}

	pools, store, err := open(ctx, "", "")
	if err != nil {
		return err
	}
	defer pools.Close()

	w := os.Stdout
	if *out != "-" {
		// Written to a temporary name and renamed at the end, so a crash
		// halfway through leaves no file that looks like a backup. A partial
		// archive in the backup directory is worse than a missing one: the
		// missing one gets noticed.
		tmp, err := os.CreateTemp(dirOf(*out), ".hearth-backup-*")
		if err != nil {
			return fmt.Errorf("create %s: %w", *out, err)
		}
		defer func() { _ = os.Remove(tmp.Name()) }()
		w = tmp
	}

	res, err := backup.Write(ctx, pools.Web, store, buildinfo.Get().Revision, w)
	if err != nil {
		return err
	}
	if *out != "-" {
		if err := w.Sync(); err != nil {
			return fmt.Errorf("flush the archive: %w", err)
		}
		name := w.Name()
		if err := w.Close(); err != nil {
			return fmt.Errorf("close the archive: %w", err)
		}
		if err := os.Rename(name, *out); err != nil {
			return fmt.Errorf("put the archive in place: %w", err)
		}
	}

	report("backed up", res)
	return nil
}

func runVerify(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("verify", flag.ExitOnError)
	in := fs.String("in", "", "the archive to check")
	pool := fs.String("pool", "", "the object pool an archive of the nightly keeps its files in (default <archive folder>/pool)")
	deep := fs.Bool("deep", false, "read and hash every pool file the archive names, not only check it is there")
	_ = fs.Parse(args)
	if *in == "" {
		return errors.New("verify needs -in")
	}

	f, err := os.Open(*in)
	if err != nil {
		return err
	}
	defer f.Close()

	res, err := backup.VerifyWith(ctx, f, backup.Options{Pool: poolFor(*pool, *in), Deep: *deep})
	if err != nil {
		return err
	}
	report("verified", res)
	fmt.Printf("taken %s from revision %s at migration %d\n",
		res.Manifest.TakenAt.Format(time.RFC3339),
		short(res.Manifest.Revision), res.Manifest.Migration)
	return nil
}

func runRestore(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("restore", flag.ExitOnError)
	in := fs.String("in", "", "the archive to restore")
	dsn := fs.String("to", "", "the database to restore into, defaulting to the configured one")
	bucket := fs.String("bucket", "", "the bucket to restore into, defaulting to the configured one")
	pool := fs.String("pool", "", "the object pool an archive of the nightly keeps its files in (default <archive folder>/pool)")
	_ = fs.Parse(args)
	if *in == "" {
		return errors.New("restore needs -in")
	}

	f, err := os.Open(*in)
	if err != nil {
		return err
	}
	defer f.Close()

	pools, store, err := open(ctx, *dsn, *bucket)
	if err != nil {
		return err
	}
	defer pools.Close()

	res, err := backup.RestoreWith(ctx, pools.Web, store, f, backup.Options{Pool: poolFor(*pool, *in)})
	if err != nil {
		return err
	}
	report("restored", res)

	problems, err := backup.Compare(ctx, pools.Web, store, &res.Manifest)
	if err != nil {
		return err
	}
	if len(problems) > 0 {
		for _, p := range problems {
			fmt.Fprintln(os.Stderr, "  "+p)
		}
		return fmt.Errorf("the restore finished and does not match the archive")
	}
	fmt.Println("every table and every file matches the archive")
	return nil
}

// runDrill is the whole point of the package.
//
// Back up the live deployment, restore it into a spare database and a spare
// bucket, compare the two, and print how long each part took. Nothing about
// the live deployment is touched: it is read, and the restore goes somewhere
// else entirely.
//
// It is a command rather than a document because a documented restore drill is
// a drill nobody runs, and the recovery window has to be a number somebody
// measured this quarter.
func runDrill(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("drill", flag.ExitOnError)
	dsn := fs.String("to", "", "a spare, empty, migrated database to restore into")
	bucket := fs.String("bucket", "", "a spare, empty bucket to restore into")
	keep := fs.String("keep", "", "write the archive here instead of a temporary file")
	in := fs.String("in", "", "rehearse the restore of an archive already taken (the nightly's), with its pool beside it, instead of taking a new one")
	_ = fs.Parse(args)
	if *dsn == "" || *bucket == "" {
		return errors.New("a drill needs -to and -bucket, pointing at a spare " +
			"database and a spare bucket. Pointing them at the live ones would " +
			"be a restore, not a rehearsal")
	}

	log := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelWarn}))
	whole := time.Now()

	live, liveStore, err := open(ctx, "", "")
	if err != nil {
		return err
	}
	defer live.Close()

	var name string
	var opt backup.Options
	if *in != "" {
		name, opt = *in, backup.Options{Pool: poolFor("", *in), Deep: true}
	} else {
		name = *keep
		if name == "" {
			tmp, err := os.CreateTemp("", "hearth-drill-*.tar")
			if err != nil {
				return err
			}
			name = tmp.Name()
			_ = tmp.Close()
			defer func() { _ = os.Remove(name) }()
		}
		// The drill rehearses the pooled backup the nightly takes: files into a pool beside the archive, read back deep, restored from it.
		poolDir, err := os.MkdirTemp("", "hearth-drill-pool-*")
		if err != nil {
			return err
		}
		defer func() { _ = os.RemoveAll(poolDir) }()
		opt = backup.Options{Pool: poolDir, Deep: true}

		f, err := os.Create(name)
		if err != nil {
			return err
		}
		taken, err := backup.WriteWith(ctx, live.Web, liveStore, buildinfo.Get().Revision, f, opt)
		if err != nil {
			f.Close()
			return err
		}
		if err := f.Close(); err != nil {
			return err
		}
		report("backed up", taken)
	}

	f, err := os.Open(name)
	if err != nil {
		return err
	}
	defer f.Close()

	checked, err := backup.VerifyWith(ctx, f, opt)
	if err != nil {
		return err
	}
	report("verified", checked)

	spare, spareStore, err := open(ctx, *dsn, *bucket)
	if err != nil {
		return err
	}
	defer spare.Close()

	// The spare has to have the schema on it. Migrating here rather than
	// insisting somebody did it first, because an empty database is exactly
	// what a real recovery starts from and the drill has to rehearse that.
	migrating := time.Now()
	if err := pg.Migrate(ctx, spare, log); err != nil {
		return fmt.Errorf("migrate the spare: %w", err)
	}
	fmt.Printf("migrated the spare in %s\n", round(time.Since(migrating)))

	if _, err := f.Seek(0, 0); err != nil {
		return err
	}
	put, err := backup.RestoreWith(ctx, spare.Web, spareStore, f, opt)
	if err != nil {
		return err
	}
	report("restored", put)

	problems, err := backup.Compare(ctx, spare.Web, spareStore, &put.Manifest)
	if err != nil {
		return err
	}
	if len(problems) > 0 {
		for _, p := range problems {
			fmt.Fprintln(os.Stderr, "  "+p)
		}
		return errors.New("the restored copy does not match the archive")
	}

	fmt.Printf("\nthe drill passed in %s\n", round(time.Since(whole)))
	fmt.Printf("recovery window: %s to restore %d rows and %d files\n",
		round(put.Took), put.Rows, put.Objects)
	fmt.Println("\nRun the acceptance suite against a server pointed at the spare " +
		"to finish the drill. A restore that loads is not the same as a restore " +
		"that works.")
	return nil
}

func report(what string, res *backup.Result) {
	fmt.Printf("%s %d rows across %d tables and %d files, %s, in %s\n",
		what, res.Rows, len(res.Manifest.Tables), res.Objects,
		humanBytes(res.Bytes), round(res.Took))
	for _, note := range res.Notes {
		fmt.Println("  " + note)
	}
}

func humanBytes(n int64) string {
	switch {
	case n < 1<<10:
		return fmt.Sprintf("%d bytes", n)
	case n < 1<<20:
		return fmt.Sprintf("%.1f KiB", float64(n)/(1<<10))
	case n < 1<<30:
		return fmt.Sprintf("%.1f MiB", float64(n)/(1<<20))
	default:
		return fmt.Sprintf("%.2f GiB", float64(n)/(1<<30))
	}
}

// round trims a duration to something a person reads as a number rather than
// as a measurement. A restore that took 4.203918ms is a restore that took 4ms.
func round(d time.Duration) time.Duration {
	switch {
	case d < time.Second:
		return d.Round(time.Millisecond)
	case d < time.Minute:
		return d.Round(10 * time.Millisecond)
	default:
		return d.Round(time.Second)
	}
}

func short(v string) string {
	if len(v) > 8 {
		return v[:8]
	}
	return v
}

func dirOf(path string) string {
	for i := len(path) - 1; i >= 0; i-- {
		if path[i] == '/' || path[i] == '\\' {
			return path[:i]
		}
	}
	return "."
}

// poolFor is the pool an archive's files are in: the one named, else the pool folder beside the archive when there is one.
func poolFor(named, archive string) string {
	if named != "" {
		return named
	}
	beside := filepath.Join(filepath.Dir(archive), "pool")
	if st, err := os.Stat(beside); err == nil && st.IsDir() {
		return beside
	}
	return ""
}

// batchPool is the pool a scheduled or one-off batch command reads and writes on. A batch run is bounded by its own deadline (the CronJob's), so it takes
// the jobs pool, which has no statement timeout, and not the web pool, whose 15 s limit is for requests. On 2026-12-31 the database sat on a volume that
// stalled for seconds at a time, and the CRM sync's timeline read, then the Mautic sync's, were cancelled with "canceling statement due to statement
// timeout" on a read that answers in milliseconds when the disk is quiet. A slow disk now slows a batch run and does not fail it.
func batchPool(p *pg.Pools) *pgxpool.Pool { return p.Jobs }
