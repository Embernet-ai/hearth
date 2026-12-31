package main

// Keeping Hearth's CRM and EmberOps in step.
//
//	hearthctl crm-sync                       what would be sent, writing nothing (the default)
//	hearthctl crm-sync -write                send it
//	hearthctl crm-sync -write -only ID,ID    only these companies
//	hearthctl crm-sync -prospects            also every company with no accounting role, as a Lead with its people
//	hearthctl crm-sync -timeline             also notes and calls, as Comments (one way)
//	hearthctl crm-sync -deals                also deals as Opportunities (dry run unless -write)
//	hearthctl crm-sync -only ID -remove      take a proof company out of EmberOps again
//	hearthctl crm-types-backfill             what Customer and Vendor types EmberOps's records call for, writing nothing (the default)
//	hearthctl crm-types-backfill -write      add them (only ever adds; a second run adds nothing)
//	hearthctl crm-types-backfill -verify     count EmberOps's Customers and Suppliers against Hearth's types and name the gaps
//
// Reads Hearth's Postgres and talks to EmberOps with a Vord service client. It
// has its own settings and does not use HEARTH_BACKEND: Hearth keeps its data in
// Postgres, the CRM included, and only a projection goes to EmberOps.

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"net/url"
	"os"
	"strings"
	"sync/atomic"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"

	"github.com/Embernet-ai/hearth/internal/authz"
	"github.com/Embernet-ai/hearth/internal/core"
	"github.com/Embernet-ai/hearth/internal/crm"
	"github.com/Embernet-ai/hearth/internal/crmsync"
	"github.com/Embernet-ai/hearth/internal/emberops"
	"github.com/Embernet-ai/hearth/internal/platform/pg"
)

func runCRMSync(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("crm-sync", flag.ExitOnError)
	write := fs.Bool("write", false, "send the records; without it nothing is written to either side")
	only := fs.String("only", "", "comma separated Hearth company ids; empty is every company")
	prospects := fs.Bool("prospects", false, "also send every company with no accounting role as a Lead, and its people as Contacts")
	timeline := fs.Bool("timeline", false, "also send Hearth's notes and calls as Comments on the matching EmberOps record")
	deals := fs.Bool("deals", false, "also send deals as Opportunities, with a Lead first for a prospect that has one (needs EmberOps to accept both)")
	show := fs.Bool("show", false, "read the EmberOps records of the -only companies back and print what is stored")
	remove := fs.Bool("remove", false, "delete the EmberOps records of the -only companies (for a proof company)")
	dsn := envFlag(fs, "dsn", "HEARTH_DATABASE_URL", "Postgres connection string, or HEARTH_DATABASE_URL")
	if err := fs.Parse(args); err != nil {
		return err
	}
	site := strings.TrimSpace(os.Getenv("CRM_SYNC_EMBEROPS_URL"))
	issuer := strings.TrimSuffix(strings.TrimSpace(os.Getenv("HEARTH_OIDC_ISSUER")), "/")
	id, secret := strings.TrimSpace(os.Getenv("CRM_SYNC_CLIENT_ID")), os.Getenv("CRM_SYNC_CLIENT_SECRET")
	audience := os.Getenv("CRM_SYNC_AUDIENCE")
	if audience == "" {
		audience = "emberops"
	}
	for name, v := range map[string]string{"CRM_SYNC_EMBEROPS_URL": site, "HEARTH_OIDC_ISSUER": issuer,
		"CRM_SYNC_CLIENT_ID": id, "CRM_SYNC_CLIENT_SECRET": secret, "HEARTH_DATABASE_URL": *dsn} {
		if v == "" {
			return fmt.Errorf("%s is required", name)
		}
	}
	base, err := url.Parse(site)
	if err != nil || base.Host == "" {
		return errors.New("CRM_SYNC_EMBEROPS_URL is not a URL")
	}
	call, err := crmCallURL()
	if err != nil {
		return err
	}
	deadline, err := crmDeadline()
	if err != nil {
		return err
	}
	// One deadline for the whole run. A normal run is 15 to 16 minutes; one that has not finished by the deadline is stopped here
	// with the step it was in, instead of holding the hourly slot until the Job's own deadline kills it with no word.
	ctx, stop := context.WithTimeout(ctx, deadline)
	defer stop()
	var step atomic.Value
	step.Store("starting")

	pools, err := pg.Open(ctx, pg.DefaultOptions(*dsn))
	if err != nil {
		return crmStopped(ctx, deadline, &step, err)
	}
	defer pools.Close()
	provider, err := discoverIssuer(ctx, issuer)
	if err != nil {
		return crmStopped(ctx, deadline, &step, fmt.Errorf("discover the identity provider: %w", err))
	}
	client := emberops.New(emberops.Config{BaseURL: base, CallURL: call, ReadRetryWait: crmReadRetryWait, Service: &emberops.ClientCredentials{
		TokenURL: provider.Endpoint().TokenURL, ClientID: id, ClientSecret: secret, Scope: audience}})

	orgID, ownerID, err := soleOwner(ctx, pools)
	if err != nil {
		return crmStopped(ctx, deadline, &step, err)
	}
	az := authz.New(batchPool(pools))
	actor, err := az.SubjectsFor(ctx, orgID, ownerID)
	if err != nil {
		return crmStopped(ctx, deadline, &step, fmt.Errorf("the acting principal for companies made from EmberOps: %w", err))
	}
	opt := crmsync.Options{Progress: func(m string) { step.Store(m); fmt.Println(m) }, Write: *write, Remove: *remove, Show: *show, Deals: *deals, Prospects: *prospects, Timeline: *timeline,
		HearthURL: os.Getenv("HEARTH_PUBLIC_BASE_URL"), OpsURL: site, TimeZone: os.Getenv("CRM_SYNC_EMBEROPS_TIMEZONE"),
		Companies: companyMaker{svc: crm.New(batchPool(pools), az), org: orgID, actor: actor},
		Contacts:  companyMaker{svc: crm.New(batchPool(pools), az), org: orgID, actor: actor}}
	for _, s := range strings.Split(*only, ",") {
		if s = strings.TrimSpace(s); s != "" {
			opt.Only = append(opt.Only, s)
		}
	}
	rep, err := crmsync.New(batchPool(pools), client, orgID).Run(ctx, opt)
	rep.Print(os.Stdout)
	var down *crmsync.OpsDownError
	if errors.As(err, &down) && !down.Long() {
		// EmberOps is away, and has been for less than three hours: a known outage. The run did nothing, kept its place and ends cleanly so nobody is paged;
		// the same outage past three hours fails the run, so it shows.
		fmt.Println(down.Error())
		return nil
	}
	if err != nil {
		return crmStopped(ctx, deadline, &step, err)
	}
	if err := ctx.Err(); err != nil {
		// Run reports a record it could not reach as failed and keeps going, so a run cut off by the deadline can come back
		// without an error of its own. It did not finish, and it says so.
		return crmStopped(ctx, deadline, &step, err)
	}
	if rep.Failed() {
		return errors.New("some records could not be written; run it again, it is safe to repeat")
	}
	return nil
}

// MakeContact makes a person the way the CRM's own form does, shared with sales.
func (m companyMaker) MakeContact(ctx context.Context, name, email, phone, title, companyID string) (string, error) {
	in := crm.Contact{Name: name, Email: email, Phone: phone, Title: title}
	if companyID != "" {
		in.CompanyID = &companyID
	}
	c, err := m.svc.CreateContact(ctx, m.org, m.actor, in)
	if err != nil {
		return "", err
	}
	if err := m.svc.Share(ctx, m.org, m.actor, c.Ref()); err != nil {
		return c.ID, fmt.Errorf("share the new contact with sales: %w", err)
	}
	return c.ID, nil
}

// companyMaker makes a company the way the CRM's own form does: its owner, its sales sharing and its created event.
type companyMaker struct {
	svc   *crm.Service
	org   string
	actor core.Subjects
}

func (m companyMaker) MakeCompany(ctx context.Context, name, kind string) (string, error) {
	c, err := m.svc.CreateCompany(ctx, m.org, m.actor, crm.Company{Name: name, Kind: kind})
	if err != nil {
		return "", err
	}
	if err := m.svc.Share(ctx, m.org, m.actor, c.Ref()); err != nil {
		return c.ID, fmt.Errorf("share the new company with sales: %w", err)
	}
	return c.ID, nil
}

// runCRMTypesBackfill marks the Hearth companies that EmberOps already holds as Customers and Suppliers with the matching
// relationship type. Dry run is the default; -verify reads both sides and says whether they agree.
func runCRMTypesBackfill(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("crm-types-backfill", flag.ExitOnError)
	write := fs.Bool("write", false, "add the types; without it nothing is written to either side")
	dry := fs.Bool("dry-run", false, "say what would be added and write nothing (this is the default)")
	verify := fs.Bool("verify", false, "count EmberOps's Customers and Suppliers against the types in Hearth and name every gap; writes nothing")
	dsn := envFlag(fs, "dsn", "HEARTH_DATABASE_URL", "Postgres connection string, or HEARTH_DATABASE_URL")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *write && (*dry || *verify) {
		return errors.New("-write cannot be combined with -dry-run or -verify")
	}
	site := strings.TrimSpace(os.Getenv("CRM_SYNC_EMBEROPS_URL"))
	issuer := strings.TrimSuffix(strings.TrimSpace(os.Getenv("HEARTH_OIDC_ISSUER")), "/")
	id, secret := strings.TrimSpace(os.Getenv("CRM_SYNC_CLIENT_ID")), os.Getenv("CRM_SYNC_CLIENT_SECRET")
	audience := os.Getenv("CRM_SYNC_AUDIENCE")
	if audience == "" {
		audience = "emberops"
	}
	for name, v := range map[string]string{"CRM_SYNC_EMBEROPS_URL": site, "HEARTH_OIDC_ISSUER": issuer,
		"CRM_SYNC_CLIENT_ID": id, "CRM_SYNC_CLIENT_SECRET": secret, "HEARTH_DATABASE_URL": *dsn} {
		if v == "" {
			return fmt.Errorf("%s is required", name)
		}
	}
	base, err := url.Parse(site)
	if err != nil || base.Host == "" {
		return errors.New("CRM_SYNC_EMBEROPS_URL is not a URL")
	}
	pools, err := pg.Open(ctx, pg.DefaultOptions(*dsn))
	if err != nil {
		return err
	}
	defer pools.Close()
	provider, err := oidc.NewProvider(ctx, issuer)
	if err != nil {
		return fmt.Errorf("discover the identity provider: %w", err)
	}
	call, err := crmCallURL()
	if err != nil {
		return err
	}
	client := emberops.New(emberops.Config{BaseURL: base, CallURL: call, ReadRetryWait: crmReadRetryWait, Service: &emberops.ClientCredentials{
		TokenURL: provider.Endpoint().TokenURL, ClientID: id, ClientSecret: secret, Scope: audience}})
	orgID, ownerID, err := soleOwner(ctx, pools)
	if err != nil {
		return err
	}
	az := authz.New(batchPool(pools))
	actor, err := az.SubjectsFor(ctx, orgID, ownerID)
	if err != nil {
		return fmt.Errorf("the acting principal for companies made from EmberOps: %w", err)
	}
	syncer := crmsync.New(batchPool(pools), client, orgID)
	if *verify {
		chk, err := syncer.VerifyTypes(ctx)
		if err != nil {
			return err
		}
		fmt.Printf("EmberOps Customers (active): %d, with the Customer type in Hearth: %d\n", chk.Parties["customer"], chk.Typed["customer"])
		fmt.Printf("EmberOps Suppliers (active): %d, with the Vendor type in Hearth: %d\n", chk.Parties["supplier"], chk.Typed["supplier"])
		fmt.Printf("Hearth companies with a customer-role type: %d, with a supplier-role type: %d\n", chk.HearthTyped["customer"], chk.HearthTyped["supplier"])
		for _, m := range chk.Missing {
			fmt.Println("missing:", m)
		}
		if !chk.OK() {
			return fmt.Errorf("%d EmberOps parties are not matched to a typed Hearth company", len(chk.Missing))
		}
		fmt.Println("every active Customer and Supplier is matched to a Hearth company that carries the type")
		return nil
	}
	maker := companyMaker{svc: crm.New(batchPool(pools), az), org: orgID, actor: actor}
	rep, err := syncer.BackfillTypes(ctx, maker, *write)
	if rep != nil {
		rep.Print(os.Stdout)
	}
	if err != nil {
		return err
	}
	if rep.Failed() {
		return errors.New("some types could not be added; run it again, it is safe to repeat")
	}
	return nil
}

// crmReadRetryWait is the first wait between the three tries of an EmberOPS read in the sync job: 4 s, then 8 s. One read that fails
// because EmberOPS restarted under it no longer fails the hourly run; a failure that outlasts the waits still does.
const crmReadRetryWait = 4 * time.Second

// crmDefaultDeadline is how long one crm-sync run may take before it stops itself. A normal hourly run is 15 to 16 minutes (the
// Jobs of 2026-12-29 read 15m and 16m), so 35 minutes is more than twice that and still ends well before the next hourly slot is
// lost for long. The chart's Job deadline sits above it, so the run's own line is the one that gets written.
const crmDefaultDeadline = 35 * time.Minute

// crmDiscoverTimeout bounds the identity provider's discovery document, which oidc.NewProvider fetches with no timeout of its own.
const crmDiscoverTimeout = 30 * time.Second

// crmDeadline reads CRM_SYNC_DEADLINE (a Go duration such as 35m); empty is crmDefaultDeadline.
func crmDeadline() (time.Duration, error) {
	v := strings.TrimSpace(os.Getenv("CRM_SYNC_DEADLINE"))
	if v == "" {
		return crmDefaultDeadline, nil
	}
	d, err := time.ParseDuration(v)
	if err != nil || d <= 0 {
		return 0, fmt.Errorf("CRM_SYNC_DEADLINE %q is not a positive duration such as 35m", v)
	}
	return d, nil
}

// crmCallURL reads CRM_SYNC_EMBEROPS_INTERNAL_URL: the EmberOps Service inside the cluster, so the sync's calls never leave through
// the public edge and come back. Empty sends calls to CRM_SYNC_EMBEROPS_URL.
func crmCallURL() (*url.URL, error) {
	v := strings.TrimSuffix(strings.TrimSpace(os.Getenv("CRM_SYNC_EMBEROPS_INTERNAL_URL")), "/")
	if v == "" {
		return nil, nil
	}
	u, err := url.Parse(v)
	if err != nil || !u.IsAbs() || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") {
		return nil, fmt.Errorf("CRM_SYNC_EMBEROPS_INTERNAL_URL must be an absolute http or https URL, got %q", v)
	}
	return u, nil
}

// discoverIssuer fetches the identity provider's discovery document under its own short timeout.
func discoverIssuer(ctx context.Context, issuer string) (*oidc.Provider, error) {
	dctx, cancel := context.WithTimeout(ctx, crmDiscoverTimeout)
	defer cancel()
	p, err := oidc.NewProvider(dctx, issuer)
	if err != nil {
		return nil, err
	}
	return p, nil
}

// crmStopped turns an error from a run that hit its deadline into one line that names the step it was in, so the Job's log says
// why it failed. Any other error passes through.
func crmStopped(ctx context.Context, deadline time.Duration, step *atomic.Value, err error) error {
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return fmt.Errorf("crm-sync stopped at its %s deadline during %q; the run is safe to repeat and the next one carries on (%v)", deadline, step.Load(), err)
	}
	return err
}
