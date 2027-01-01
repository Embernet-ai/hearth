// Command hearth is the whole product: one binary, serving HTTP, running its
// own background jobs, backed by Postgres.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/Embernet-ai/hearth/internal/mailforward"
	"github.com/Embernet-ai/hearth/internal/mailtools"
	"github.com/Embernet-ai/hearth/internal/meetings"
	"github.com/Embernet-ai/hearth/internal/moxadmin"
	"github.com/Embernet-ai/hearth/internal/remotearchive"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/Embernet-ai/hearth/internal/agents"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Embernet-ai/hearth/internal/api"
	"github.com/Embernet-ai/hearth/internal/archivekinds"
	"github.com/Embernet-ai/hearth/internal/assistant"
	"github.com/Embernet-ai/hearth/internal/audience"
	"github.com/Embernet-ai/hearth/internal/audit"
	"github.com/Embernet-ai/hearth/internal/auth"
	"github.com/Embernet-ai/hearth/internal/authz"
	"github.com/Embernet-ai/hearth/internal/blocklist"
	"github.com/Embernet-ai/hearth/internal/calendar"
	"github.com/Embernet-ai/hearth/internal/calls"
	"github.com/Embernet-ai/hearth/internal/canvas"
	"github.com/Embernet-ai/hearth/internal/channels"
	"github.com/Embernet-ai/hearth/internal/collab"
	"github.com/Embernet-ai/hearth/internal/comments"
	"github.com/Embernet-ai/hearth/internal/companyzone"
	"github.com/Embernet-ai/hearth/internal/connect"
	"github.com/Embernet-ai/hearth/internal/core"
	"github.com/Embernet-ai/hearth/internal/crm"
	"github.com/Embernet-ai/hearth/internal/crm/crmviews"
	"github.com/Embernet-ai/hearth/internal/crmforms"
	"github.com/Embernet-ai/hearth/internal/crmmarketing"
	"github.com/Embernet-ai/hearth/internal/crmops"
	"github.com/Embernet-ai/hearth/internal/dav"
	"github.com/Embernet-ai/hearth/internal/deckpub"
	"github.com/Embernet-ai/hearth/internal/deckqa"
	"github.com/Embernet-ai/hearth/internal/deptmetrics"
	"github.com/Embernet-ai/hearth/internal/deptreq"
	"github.com/Embernet-ai/hearth/internal/dlp"
	"github.com/Embernet-ai/hearth/internal/docs"
	"github.com/Embernet-ai/hearth/internal/emberops"
	"github.com/Embernet-ai/hearth/internal/emberops/stores"
	"github.com/Embernet-ai/hearth/internal/esign"
	"github.com/Embernet-ai/hearth/internal/files"
	"github.com/Embernet-ai/hearth/internal/forms"
	"github.com/Embernet-ai/hearth/internal/github"
	"github.com/Embernet-ai/hearth/internal/google"
	"github.com/Embernet-ai/hearth/internal/hubassert"
	"github.com/Embernet-ai/hearth/internal/jobs"
	"github.com/Embernet-ai/hearth/internal/m365"
	"github.com/Embernet-ai/hearth/internal/machine"
	hmail "github.com/Embernet-ai/hearth/internal/mail"
	"github.com/Embernet-ai/hearth/internal/mailint"
	"github.com/Embernet-ai/hearth/internal/mailsettings"
	"github.com/Embernet-ai/hearth/internal/maint"
	"github.com/Embernet-ai/hearth/internal/mautic"
	"github.com/Embernet-ai/hearth/internal/mcpconn"
	"github.com/Embernet-ai/hearth/internal/mcpserver"
	"github.com/Embernet-ai/hearth/internal/notebook"
	"github.com/Embernet-ai/hearth/internal/notify"
	"github.com/Embernet-ai/hearth/internal/offline"
	"github.com/Embernet-ai/hearth/internal/plant"
	"github.com/Embernet-ai/hearth/internal/platform/blob"
	"github.com/Embernet-ai/hearth/internal/platform/buildinfo"
	"github.com/Embernet-ai/hearth/internal/platform/config"
	"github.com/Embernet-ai/hearth/internal/platform/httpx"
	"github.com/Embernet-ai/hearth/internal/platform/keycheck"
	"github.com/Embernet-ai/hearth/internal/platform/mail"
	"github.com/Embernet-ai/hearth/internal/platform/metrics"
	"github.com/Embernet-ai/hearth/internal/platform/pg"
	"github.com/Embernet-ai/hearth/internal/platform/secret"
	"github.com/Embernet-ai/hearth/internal/platform/tokens"
	"github.com/Embernet-ai/hearth/internal/playground"
	"github.com/Embernet-ai/hearth/internal/pubsearch"
	"github.com/Embernet-ai/hearth/internal/push"
	"github.com/Embernet-ai/hearth/internal/quicknotes"
	"github.com/Embernet-ai/hearth/internal/realtime"
	"github.com/Embernet-ai/hearth/internal/reportappr"
	"github.com/Embernet-ai/hearth/internal/reportroll"
	"github.com/Embernet-ai/hearth/internal/rules"
	"github.com/Embernet-ai/hearth/internal/safefetch"
	"github.com/Embernet-ai/hearth/internal/schedule"
	"github.com/Embernet-ai/hearth/internal/scim"
	"github.com/Embernet-ai/hearth/internal/scripting"
	"github.com/Embernet-ai/hearth/internal/sealed"
	"github.com/Embernet-ai/hearth/internal/search"
	"github.com/Embernet-ai/hearth/internal/sheetnotify"
	"github.com/Embernet-ai/hearth/internal/sheetpub"
	"github.com/Embernet-ai/hearth/internal/sheets"
	"github.com/Embernet-ai/hearth/internal/sites"
	"github.com/Embernet-ai/hearth/internal/slides"
	"github.com/Embernet-ai/hearth/internal/social"
	"github.com/Embernet-ai/hearth/internal/teams"
	"github.com/Embernet-ai/hearth/internal/thothsearch"
	"github.com/Embernet-ai/hearth/internal/timelog"
	"github.com/Embernet-ai/hearth/internal/timeoff"
	"github.com/Embernet-ai/hearth/internal/tools"
	"github.com/Embernet-ai/hearth/internal/university"
	"github.com/Embernet-ai/hearth/internal/usearch"
	"github.com/Embernet-ai/hearth/internal/userzone"
	"github.com/Embernet-ai/hearth/internal/views"
	"github.com/Embernet-ai/hearth/internal/vordsync"
	"github.com/Embernet-ai/hearth/internal/web"
	"github.com/Embernet-ai/hearth/internal/workspace"
)

func main() {
	if err := run(); err != nil {
		// Config errors are joined, so print them one per line. An operator
		// fixing a deployment wants the whole list, not one per restart.
		fmt.Fprintf(os.Stderr, "hearth: %v\n", err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("configuration:\n%w", err)
	}

	// Every page, report and digest reads the company's clock, Eastern. Stored times stay UTC.
	zone, err := companyzone.Apply()
	if err != nil {
		return err
	}

	log := newLogger(cfg)
	b := buildinfo.Get()
	log.Info("starting",
		"env", cfg.Env,
		"addr", cfg.Addr,
		"public_base_url", cfg.PublicBaseURL.String(),
		"timezone", zone.String(),
		"revision", b.Revision,
		"profile", b.Profile,
		"dirty", b.Dirty,
	)

	// A development build must never reach production. The predecessor relied
	// on CI grepping pushed images for a feature flag; this refuses to start.
	if cfg.IsProduction() && buildinfo.DevBuild() {
		return errors.New("refusing to start: this is a dev build (-tags dev) and HEARTH_ENV=production")
	}

	// Startup work gets its own bounded context. Without it, an unreachable
	// database makes the process hang at boot rather than fail, and a pod that
	// hangs is harder to diagnose than one that exits with a reason.
	ctx0, cancelStartup := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancelStartup()

	pools, err := pg.Open(ctx0, pg.DefaultOptions(cfg.DatabaseURL))
	if err != nil {
		return err
	}
	defer pools.Close()
	log.Info("database connected")

	if err := pg.Migrate(ctx0, pools, log); err != nil {
		return fmt.Errorf("migrate: %w", err)
	}

	// Files are one feature, not the whole app: a pod that starts while the object store is away (it restarts, or moves) still comes up and serves
	// everything that is not a file. The store starts marked down and is watched below, and it comes back by itself.
	blobCfg := cfg.Blob()
	blobCfg.AllowDown = true
	store, err := blob.Open(ctx0, blobCfg)
	if err != nil {
		return err
	}
	if !store.Available() {
		log.Warn("object storage is not reachable at start, files are unavailable until it answers", "backend", store.Backend(), "endpoint", store.InternalEndpoint())
	}
	log.Info("object storage connected",
		"backend", store.Backend(),
		"bucket", store.Bucket(),
		"endpoint", store.InternalEndpoint())

	azSvc := authz.New(pools.Web)
	sitesSvc := sites.New(pools.Web, azSvc)
	calendarSvc := calendar.New(pools.Web)

	// Encryption, for the few values that must be read back rather than hashed.
	// Absent is supported and disables what depends on it, rather than storing a
	// long-lived third-party credential in the clear.
	var box *secret.Box
	if cfg.EncryptionKey != "" {
		key, err := secret.ParseKey(cfg.EncryptionKey)
		if err != nil {
			return fmt.Errorf("HEARTH_ENCRYPTION_KEY: %w", err)
		}
		if box, err = secret.New(key); err != nil {
			return err
		}
		// A key that cannot open what this installation already sealed stops the start here, with what to restore, rather than failing one feature at a time (bead 223cb0).
		if err := keycheck.Check(ctx0, pools.Web, box); err != nil {
			return err
		}
	}

	// Google, per person. Needs both the client credentials and somewhere safe
	// to put a refresh token, so it stays off unless both are present.
	var googleSvc *google.Service
	googleCfg := google.Config{
		ClientID:     cfg.GoogleClientID,
		ClientSecret: cfg.GoogleClientSecret,
		RedirectURL:  cfg.PublicBaseURL.String() + "/integrations/google/callback",
	}
	switch {
	case !googleCfg.Enabled():
		log.Info("google is not configured; the integration is off")
	case box == nil:
		log.Warn("google is configured but HEARTH_ENCRYPTION_KEY is not, so a " +
			"refresh token could not be stored safely. The integration stays off")
	default:
		googleSvc = google.New(pools.Web, googleCfg, box)
		log.Info("google enabled", "redirect", googleCfg.RedirectURL)
	}
	// The Marketing, Forms and Social areas and the Tools launcher. Each is only built when its address and credentials are
	// set; an area whose app is not set up still opens and says what to set.
	var marketingClient *mautic.Client
	if cfg.MarketingURL != "" {
		marketingClient = mautic.New(cfg.MarketingURL, cfg.MarketingClientID, cfg.MarketingClientSecret)
		log.Info("marketing area connected", "url", cfg.MarketingURL)
	}
	var formsClient *forms.Client
	if cfg.FormsURL != "" {
		formsClient = forms.New(cfg.FormsURL, cfg.FormsAPIKey)
		log.Info("forms area connected", "url", cfg.FormsURL)
	}
	var socialClient *social.Client
	if cfg.SocialURL != "" {
		socialClient = social.New(cfg.SocialURL, cfg.SocialAPIKey)
		log.Info("social area connected", "url", cfg.SocialURL)
	}
	// Archive and restore for what those apps hold. An app that is not set up stays a true nil, never a nil pointer in an
	// interface.
	remoteArchive := remotearchive.New(pools.Web)
	if formsClient != nil {
		remoteArchive.Forms = formsClient
	}
	if socialClient != nil {
		remoteArchive.Social = socialClient
	}
	if marketingClient != nil {
		remoteArchive.Marketing = marketingClient
	}
	toolCards, err := tools.Parse(cfg.ToolsJSON)
	if err != nil {
		return err
	}
	toolCards, err = tools.WithPhone(toolCards, cfg.PhoneURL)
	if err != nil {
		return err
	}

	// Microsoft 365, per person, on the same footing as Google above.
	var msSvc *m365.Service
	msCfg := m365.Config{
		ClientID: cfg.MicrosoftClientID, ClientSecret: cfg.MicrosoftClientSecret,
		RedirectURL: cfg.PublicBaseURL.String() + "/integrations/microsoft/callback",
	}
	switch {
	case !msCfg.Enabled():
		log.Info("microsoft 365 is not configured; its connectors are off")
	case box == nil:
		log.Warn("microsoft 365 is configured but HEARTH_ENCRYPTION_KEY is not, so a refresh token could not be " +
			"stored safely. Its connectors stay off")
	default:
		msSvc = m365.New(pools.Web, msCfg, box)
		log.Info("microsoft 365 enabled", "redirect", msCfg.RedirectURL)
	}
	docsSvc := docs.New(pools.Web, azSvc)
	authSvc := auth.New(pools.Web, azSvc, cfg.PublicBaseURL.Scheme == "https")
	// The block list: people and companies nobody contacts. Every mail send, every marketing send and the Mautic sync asks it.
	blockSvc := blocklist.New(pools.Web, authSvc)
	// The workspace suite: retention and legal hold, eDiscovery, usage, devices, rooms, booking pages and the wiki.
	wsSvc := workspace.New(pools.Web, authSvc, blockSvc)
	if marketingClient != nil {
		marketingClient.SetBlocks(blockSvc)
	}

	// Sign-in from the dashboard's signed assertion, for Hearth opened inside EmberCORE. Optional.
	var assertionV *auth.AssertionVerifier
	if cfg.AssertionPublicKey != "" {
		if assertionV, err = auth.NewAssertionVerifier(cfg.AssertionPublicKey, cfg.AssertionAudience); err != nil {
			return fmt.Errorf("dashboard sign-in: %w", err)
		}
		log.Info("dashboard assertion sign-in enabled", "audience", cfg.AssertionAudience)
	}

	filesSvc := files.New(pools.Web, store)
	viewsSvc := views.New(pools.Web)
	channelsSvc := channels.New(pools.Web, azSvc)
	timeSvc := timelog.New(pools.Web, azSvc)

	hub := realtime.NewHub(log)
	// Editing together: documents edit as text, sheets as a grid.
	collabEngine := collab.New(pools.Web, azSvc, hub, log)
	collabEngine.Register(docs.KindSheet, sheets.Kind{})
	// Scripts run as a person; a trigger set up earlier runs as the person who set it, so the service can read anyone's access.
	go scripting.Warm() // compile the engine in the background so the first script is not the one to wait for
	scriptSvc := scripting.NewService(pools.Web, collabEngine).WithRecords(docsSvc).WithFetcher(safefetch.New(safefetch.Options{MaxBytes: 5 << 20, Timeout: 12 * time.Second, CacheFor: time.Minute, CacheMax: 64}))
	scriptSvc.SetSubjects(azSvc.SubjectsFor)
	collabEngine.Register(docs.KindDeck, slides.Kind{})
	commentSvc := comments.New(pools.Web, azSvc, hub)
	deckQASvc := deckqa.New(pools.Web)
	deckPubSvc := deckpub.New(pools.Web)
	sheetPubSvc := sheetpub.New(pools.Web)

	// Single sign-on is optional. Discovery happens HERE, at startup, so a
	// wrong issuer fails loudly now rather than on somebody's first login.
	var oidcRP *auth.OIDC
	for claim, c := range cfg.OIDCRoleMap {
		if !slices.Contains(auth.MappableCapabilities, c) {
			return fmt.Errorf("HEARTH_OIDC_ROLE_MAP: %q maps to %q, which is not one of %s", claim, c,
				strings.Join(auth.MappableCapabilities, ", "))
		}
	}
	if cfg.BootstrapOwnerEmail != "" {
		// A fresh install is never left on the open /setup page: the owner is made here, before anything listens, and signs in through
		// single sign-on (their first sign-in with this address adopts the account).
		made, err := authSvc.BootstrapOwner(ctx0, cfg.BootstrapOrg, cfg.BootstrapOwnerName, cfg.BootstrapOwnerEmail)
		if err != nil {
			return fmt.Errorf("bootstrap owner: %w", err)
		}
		if made {
			log.Info("bootstrap owner made", "org", cfg.BootstrapOrg)
		}
	}
	if cfg.SSOEnabled() {
		oidcRP, err = auth.NewOIDC(ctx0, authSvc, auth.OIDCConfig{
			Issuer:         cfg.OIDCIssuer,
			ClientID:       cfg.OIDCClientID,
			ClientSecret:   cfg.OIDCClientSecret,
			RedirectURL:    cfg.PublicBaseURL.String() + "/auth/callback",
			Scopes:         oidcScopes(cfg),
			AllowedDomains: cfg.OIDCAllowedDomains,
			RequiredRoles:  cfg.OIDCRequiredRoles,
			RequiredOrg:    cfg.OIDCRequiredOrg,
			GuestRoles:     cfg.OIDCGuestRoles, GuestDomains: cfg.OIDCGuestDomains,
			Provider: cfg.OIDCProvider, Tenant: cfg.MicrosoftTenant, AllowedTenants: cfg.MicrosoftAllowedTenants,
			HostedDomain: cfg.GoogleHostedDomain, RoleMap: cfg.OIDCRoleMap,
		}, cfg.PublicBaseURL.Scheme == "https")
		if err != nil {
			return fmt.Errorf("single sign-on: %w", err)
		}
		log.Info("single sign-on enabled",
			"issuer", cfg.OIDCIssuer,
			"redirect", cfg.PublicBaseURL.String()+"/auth/callback",
			"allowed_domains", cfg.OIDCAllowedDomains)
		if len(cfg.OIDCAllowedDomains) == 0 && cfg.OIDCRequiredOrg == "" {
			// Loud, because the default accepts anyone the provider vouches
			// for, including guests invited for unrelated reasons.
			log.Warn("single sign-on accepts ANY identity the provider vouches for; " +
				"set HEARTH_OIDC_ALLOWED_DOMAINS to restrict it")
		}
	}

	// EmberOPS back end: keep each person's Vord tokens in their session, so
	// EmberOPS can be called as them, and build the client. Config validation
	// has already required SSO, the encryption key and the service client.
	var ops *emberops.Client
	if cfg.EmberOPSBackend() {
		authSvc.EnableVordTokens(box, oidcRP.OAuth())
		ops = emberops.New(emberops.Config{
			BaseURL:  cfg.EmberOPSURL,
			CallURL:  cfg.EmberOPSInternalURL,
			CacheTTL: cfg.EmberOPSCacheTTL,
			Service: &emberops.ClientCredentials{
				TokenURL: oidcRP.OAuth().Endpoint.TokenURL, ClientID: cfg.EmberOPSClientID,
				ClientSecret: cfg.EmberOPSClientSecret, Scope: cfg.EmberOPSAudience,
			},
		})
		log.Info("storage back end: emberops", "url", cfg.EmberOPSURL, "audience", cfg.EmberOPSAudience)
	} else {
		log.Info("storage back end: postgres")
	}

	// The queue runs on the jobs pool, which has no statement timeout: a claim
	// under contention can legitimately wait, and a reindex legitimately takes
	// minutes. Putting it on the web pool would make both look like failures.
	queue := jobs.NewQueue(pools.Jobs, cfg.WorkerLease)
	relay := jobs.NewRelay(pools.Jobs, log)

	worker := jobs.NewWorker(queue, relay, log, jobs.WorkerOptions{
		Concurrency: cfg.WorkerConcurrency,
		Lease:       cfg.WorkerLease,
		ID:          workerID(),
	})
	worker.Handle(web.SelfTestKind, web.SelfTestHandler())

	// Search. Postgres is the floor and is always present; OpenSearch is an
	// enhancement, and its absence is a supported configuration rather than a
	// degraded one. Postgres full text cannot be down while the application is
	// up, which is the property that makes a search box worth typing into.
	pgSearch := search.NewPostgres(pools.Web)
	var cluster *search.OpenSearch
	if cfg.SearchClusterEnabled() {
		cluster = search.NewOpenSearch(search.OpenSearchConfig{
			URL:      cfg.OpenSearchURL,
			Index:    cfg.OpenSearchIndex,
			Username: cfg.OpenSearchUsername,
			Password: cfg.OpenSearchPassword,
		})
		// Created at boot rather than on the first index job. An index that
		// autocreates from a document gets a guessed mapping, and then the
		// subject list is analysed as text and the permission filter matches
		// everything.
		if err := cluster.EnsureIndex(ctx0); err != nil {
			// Not fatal. The whole point of the fallback is that the product
			// works without this, and refusing to start would turn a cluster
			// restart into an outage of everything.
			log.Warn("search cluster is not reachable at startup; "+
				"searching will use Postgres until it returns", "error", err)
		} else {
			log.Info("search cluster ready", "url", cfg.OpenSearchURL, "index", cfg.OpenSearchIndex)
		}
	} else {
		log.Info("no search cluster configured; searching uses Postgres full text")
	}

	var target search.Indexer
	if cluster != nil {
		target = cluster
	}
	var primary search.Engine
	if cluster != nil {
		primary = cluster
	}
	searchSvc := search.New(primary, pgSearch)

	// Notifications. The relay is optional and its absence is silent by
	// design: an inbox that works with no mail server is the normal state of a
	// fresh install, and filling the dead letter table with mail that was
	// never going to be sent helps nobody.
	relayMail := mail.New(mail.Config{
		Host: cfg.SMTPHost, From: cfg.SMTPFrom,
		Username: cfg.SMTPUsername, Password: cfg.SMTPPassword,
		StartTLS: cfg.SMTPStartTLS,
	})
	if relayMail.Configured() {
		log.Info("email enabled", "relay", cfg.SMTPHost, "from", cfg.SMTPFrom)
	} else {
		log.Info("no mail relay configured; notifications stay in the inbox")
	}
	// Each org can configure its own relay (Settings > Email); the org-aware
	// mailer reads those at send time and falls back to the env relay above
	// for an org that has set up none of its own.
	mailSettings := mailsettings.New(pools.Web, box)
	orgMailer := mailsettings.NewMailer(mailSettings, relayMail)
	// a sheet's conditional notification rules mail after each committed edit and keep their trigger history
	sheetNotify := sheetnotify.New(pools.Web, orgMailer, log)
	collabEngine.OnCommit(sheetNotify.Committed)
	notifySvc := notify.New(pools.Web)
	// The bell moves the moment an inbox row exists: the person's own live stream is told, and the page asks for its count again.
	notifySvc.OnDelivered(func(principalID string) {
		hub.Publish(realtime.PersonTopic(principalID), realtime.Event{Name: "inbox", Data: "new"})
	})
	esignSvc := esign.New(pools.Web, box, orgMailer, notifySvc, cfg.PublicBaseURL.String(), log)
	// Web Push: the installed app rings when it is closed. It needs nothing beyond this process and an
	// outbound connection to the browsers' push services. A key that cannot be read turns push off and
	// says so; it never stops Hearth from starting.
	var pushSvc *push.Service
	if vk, err := push.LoadKeys(ctx0, pools.Web, cfg.VAPIDKeyFile, box); err != nil {
		log.Error("web push is off", "error", err)
	} else {
		subject := cfg.PushSubject
		if subject == "" {
			subject = cfg.PublicBaseURL.String()
		}
		if pushSvc, err = push.New(pools.Web, push.Options{Keys: vk, Subject: subject, Log: log}); err != nil {
			return err
		}
		notifySvc.SetPusher(pushSvc)
	}
	fanout := notify.NewFanout(pools.Jobs, notifySvc, queue, orgMailer,
		cfg.PublicBaseURL.String(), log)
	fanout.Register(worker)
	notifySvc.SetEmailer(fanout.EmailNow)
	relay.Route(notify.Routes()...)
	search.NewPipeline(pools.Jobs, target, store, queue, log).Register(worker)
	relay.Route(search.Routes()...)

	// Automations. After notifications, because a rule can notify and the
	// service it calls has to exist first.
	rulesSvc := rules.New(pools.Web)
	engine := rules.NewEngine(pools.Jobs, rulesSvc, docsSvc, channelsSvc, notifySvc, queue, log)
	engine.Register(worker)
	relay.Route(rules.Routes()...)

	// Preventive maintenance. After rules, because a generated work order is an
	// ordinary work order and the rules that apply to one apply to it.
	maintSvc := maint.New(pools.Web, azSvc, docsSvc)
	//
	// With the EmberOPS back end the CMMS addon generates the work orders from
	// its Maintenance Plans, so Hearth's generator is not registered at all:
	// running both would raise every occurrence twice. The page's "raise now"
	// button is refused in that mode (a nil generator).
	var pm *maint.Generator
	if ops == nil {
		pm = maint.NewGenerator(maintSvc, queue, log)
		pm.Register(worker)
		relay.Route(maint.Routes()...)
	}

	// The plant tree. It needs nothing from the queue: a rollup is a query, not
	// a maintained total, so there is no counter to drift out of step with the
	// rows it summarises.
	plantSvc := plant.New(pools.Web, azSvc)

	// Contacts, companies, and parts. Ordinary entities on the same grants and
	// the same search, which is why this line is the whole wiring.
	crmSvc := crm.New(pools.Web, azSvc)

	// The Microsoft 365 and Google Workspace connectors. On the standalone back end they write to Hearth's own tables. With
	// EmberOPS holding the records they still run: the calendar sync reads and sends the events a person makes in Hearth from
	// EmberOPS and keeps what a provider brings in in Hearth's own table, which the calendar already reads; contacts use Hearth's
	// CRM while it holds the people; and the connectors that need records EmberOPS owns say they are not available here.
	var connectSvc *connect.Service
	if googleSvc != nil || msSvc != nil {
		var backends []connect.Backend
		if googleSvc != nil {
			backends = append(backends, googleSvc)
		}
		if msSvc != nil {
			backends = append(backends, msSvc)
		}
		deps := connect.Deps{DB: pools.Web, Authz: azSvc, CRM: crmSvc, Docs: docsSvc, Files: filesSvc, Log: log, Blocks: blockSvc}
		if ops != nil {
			deps.Events = &stores.ConnectEvents{EventStore: connect.NewPGEvents(pools.Web), Base: stores.Base{C: ops, Loc: cfg.EmberOPSTimezone}, Dir: stores.Directory{C: ops}}
			if cfg.EmberOPSCRMParties == "emberops" {
				deps.Unavailable = map[connect.Kind]string{}
				deps.Unavailable[connect.Contacts] = "On this installation customers, suppliers and contacts are kept in EmberOps, not in Hearth."
			}
		}
		connectSvc = connect.New(deps, backends...)
		var next interface {
			Notify(context.Context, push.Message)
		}
		if pushSvc != nil {
			next = pushSvc
		}
		notifySvc.SetPusher(connectSvc.NewChatNotifier(sealerOf(box), cfg.PublicBaseURL.String(), next))
	}

	// Email in and out, and the phone log. The domain on a generated
	// Message-ID has to resolve or half the world files the reply as spam, so
	// it comes from the public base URL rather than from a guess.
	mailSvc := mailint.New(pools.Web, docsSvc, channelsSvc, crmSvc,
		cfg.PublicBaseURL.Hostname())
	callsSvc := calls.New(pools.Web, azSvc, filesSvc)
	meetSvc := meetings.New(pools.Web, meetings.Config{URL: cfg.LiveKitURL, APIURL: cfg.LiveKitAPIURL, APIKey: cfg.LiveKitAPIKey, APISecret: cfg.LiveKitAPISecret, DialIn: cfg.LiveKitDialIn},
		func(ctx context.Context, org, who, id string) error {
			_, err := channelsSvc.Get(ctx, org, who, id)
			return err
		})

	// Agents, which are principals, and the protocol endpoint they reach the
	// product through. Every tool behind it goes through the same authz call a
	// person's request hits, which is what makes "an agent cannot read what it
	// was not granted" true by construction.
	agentsSvc := agents.New(pools.Web, azSvc)
	mcpSrv := agents.NewConnector(agentsSvc, docsSvc, searchSvc, plantSvc, cfg.AgentsSuggestOnly)
	canvasSvc := canvas.New(pools.Web, azSvc)

	// The public API, and the webhooks that go out of it. Both hang off the
	// same services the pages use, so neither can answer a question the
	// interface would refuse.
	apiSvc := api.New(pools.Web, azSvc, docsSvc).WithPictures(cfg.PublicBaseURL.String(), cfg.OIDCIssuer).WithCRM(crmSvc, salesFor(ops == nil || cfg.EmberOPSCRMParties != "emberops", crmSvc))
	// The CRM API's routes, as connector tools, on the same condition.
	mcpSrv.Add(apiSvc.CRMTools())
	api.NewDispatcher(pools.Jobs, queue, log).Register(worker)
	relay.Route(api.Routes()...)
	worker.Handle(mailint.SendKind, web.SendHandler(relayMail, blockSvc))

	// Work done at the machine with no signal. This service stores nothing but
	// the record of what a phone sent and how it went; the actions themselves
	// are replayed through the site's own handlers, so there is no second write
	// path here to keep in step with the first.
	offlineSvc := offline.New(pools.Web)
	housekeeping := offline.NewHousekeeper(offlineSvc, queue, log)
	housekeeping.Register(worker)

	// Teams, the audit log, and the directory that pushes people at us.
	//
	// Teams needs nothing from anywhere: a team is a grant subject, and the
	// authz service has resolved team subjects since the substrate. The audit
	// service here only reads; every write goes in beside the change it
	// describes, in that change's own transaction.
	teamsSvc := teams.New(pools.Web)
	auditSvc := audit.New(pools.Web)
	scimSvc := scim.New(pools.Web, teamsSvc, authSvc, log)

	timeSvc.SetNotifier(web.NewTimeNotifier(notifySvc))
	timeOffSvc := timeoff.New(pools.Web, web.NewTimeOffNotifier(notifySvc))
	deptReqSvc := deptreq.New(pools.Web, web.NewDeptRequestNotifier(notifySvc))

	// One place decides where each domain's data lives. Postgres is the
	// default; EmberOPS swaps in the domains the emberops_hearth addon models.
	set := stores.Postgres(stores.PG{
		Docs: docsSvc, Views: viewsSvc, Rules: rulesSvc, Teams: teamsSvc, Time: timeSvc, TimeOff: timeOffSvc,
		Maint: maintSvc, Plant: plantSvc, CRM: crmSvc, DeptReqs: deptReqSvc, Calendar: calendarSvc, Canvas: canvasSvc,
	})
	// Work orders, assets and purchase orders are made in EmberOps. With EmberOps connected the EmberOps stores below make them there; with
	// none, nothing makes them.
	set.Docs = docs.NoPlant(set.Docs)
	var spaceSync *stores.SpaceSync
	if ops != nil {
		spaceSync = &stores.SpaceSync{C: ops, Source: plantSvc, Dir: stores.Directory{C: ops}, Loc: cfg.EmberOPSTimezone, Log: log,
			Real: func(ctx context.Context, orgID string) (bool, error) {
				var real bool
				err := pools.Web.QueryRow(ctx, `SELECT playground_of IS NULL FROM orgs WHERE id = $1`, orgID).Scan(&real)
				return real, err
			}}
		set = stores.EmberOPS(ops, stores.PG{
			Docs: docsSvc, Views: viewsSvc, Rules: rulesSvc, Teams: teamsSvc, Time: timeSvc, TimeOff: timeOffSvc,
			Maint: maintSvc, Plant: plantSvc, CRM: crmSvc, DeptReqs: deptReqSvc, Calendar: calendarSvc, Canvas: canvasSvc,
		}, stores.Options{
			Loc:                  cfg.EmberOPSTimezone,
			Authz:                azSvc,
			Spaces:               spaceSync,
			CurrencyPerCent:      cfg.EmberOPSCurrencyPerCent,
			CRMPartiesInEmberOPS: cfg.EmberOPSCRMParties == "emberops",
			TimeOffNotify:        web.NewTimeOffNotifier(notifySvc),
			DeptReqNotify:        web.NewDeptRequestNotifier(notifySvc),
			TimeNotify:           web.NewTimeNotifier(notifySvc),
			Audit:                pools.Web,
			Retry:                queue,
		})
		if d, ok := set.Docs.(*stores.Docs); ok {
			worker.Handle(stores.PushKind, d.RetryPush)
		}
	}
	if connectSvc != nil {
		// What a person imports from a drive is made by the same stores their own work is, so with EmberOps behind Hearth it lands in
		// EmberOps (the record, the spine and the space copy) and not only in Postgres.
		connectSvc.WithStores(set.Docs, plantFolders{set.Plant})
	}
	// Repeating events sit over whichever store keeps single events, so the page, the feed, the assistant and the calendar apps all
	// read the same occurrences.
	calSeries := calendar.NewSeries(pools.Web, nil)
	// With EmberOPS behind Hearth the events are not in Postgres, so the reminders job reads them from the store that has them.
	reminderSource, _ := set.Calendar.(calendar.ReminderSource)
	set.Calendar = calendar.WithSeries(set.Calendar, calSeries)
	// A guest's event is the organizer's: invitations, answers and what reaches a guest when it changes (internal/calendar/attendees.go).
	set.Calendar = calendar.WithGuests(set.Calendar, calendar.NewAttendees(pools.Web, calSeries).WithNotifier(web.NewCalendarNotifier(notifySvc)))
	// Reminders before an event starts: kept per person and event, told through the same inbox and push as every other note.
	calReminders := calendar.NewReminders(pools.Web, calSeries).WithNotifier(web.NewCalendarNotifier(notifySvc)).WithZones(userzone.New(pools.Web))
	if reminderSource != nil {
		calReminders.WithSource(reminderSource)
	}
	calendar.Use(calReminders)
	// Scheduling and the time clock: shifts, swaps, availability, wages, and the geofenced punch. A punch starts a time entry
	// in whichever back end holds time, so the timer is the Set's. With EmberOPS each change is also copied there.
	schedSvc := schedule.New(pools.Web, set.Time, web.NewScheduleNotifier(notifySvc))
	var schedSync *stores.ScheduleSync
	if ops != nil {
		schedSync = &stores.ScheduleSync{Base: stores.Base{C: ops, Loc: cfg.EmberOPSTimezone}, Dir: stores.Directory{C: ops}, Log: log}
		schedSvc.WithMirror(schedSync.Write).WithEvents(schedSync).WithoutBackgroundStop()
		if eoff, ok := set.TimeOff.(interface {
			ApprovedBetween(context.Context, time.Time, time.Time) ([]schedule.Off, error)
		}); ok {
			schedSvc.WithOff(func(ctx context.Context, _ string, from, to time.Time) ([]schedule.Off, error) {
				return eoff.ApprovedBetween(ctx, from, to)
			})
		}
	}
	// With EmberOPS holding the records, a person has to exist there before their first page works: their User, their
	// Employee and the approver link. emberops-migrate made them once; this makes them for whoever signs in next.
	var peopleSync web.PersonSync
	if ops != nil {
		ep := &stores.People{Base: stores.Base{C: ops, Loc: cfg.EmberOPSTimezone}, Source: stores.PGPerson{DB: pools.Web}, Log: log}
		peopleSync = ep
		if oidcRP != nil {
			oidcRP.OnSignIn = func(ctx context.Context, orgID, principalID string) {
				ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
				defer cancel()
				if err := ep.Ensure(ctx, orgID, principalID); err != nil {
					log.WarnContext(ctx, "could not make the signed-in person's EmberOPS account", "person", principalID, "error", err)
				}
			}
		}
	}
	// The admin time removal answers from whichever back end holds the time.
	apiSvc.WithTime(set.Time)
	apiSvc.WithSpaces(set.Plant)
	apiSvc.WithFiles(filesSvc, docsSvc)
	// Time off for the people who decide it, over the API and as connector tools, through the
	// same store as the page so it reaches EmberOps on that back end.
	apiSvc.WithTimeOff(set.TimeOff)
	mcpSrv.Add(apiSvc.TimeOffTools())
	apiSvc.WithSchedule(schedSvc)
	mcpSrv.Add(apiSvc.ScheduleTools())
	// The Machine: the locked system channel, its scheduled jobs, and the tools to post as the system and add jobs.
	// EmberNet University: Hearth assigns, the learning platform (Frappe LMS inside EmberOps) teaches. On when a platform address is set.
	var uniSvc *university.Service
	universityToken := cfg.UniversityTokenURL
	if universityToken == "" && oidcRP != nil {
		universityToken = oidcRP.OAuth().Endpoint.TokenURL
	}
	if cfg.UniversityURL != nil && universityToken != "" {
		uc := ops
		if uc == nil || cfg.UniversityClientID != "" {
			uc = emberops.New(emberops.Config{
				BaseURL: cfg.UniversityURL,
				Service: &emberops.ClientCredentials{
					TokenURL: universityToken, ClientID: cfg.UniversityClientID,
					ClientSecret: cfg.UniversityClientSecret, Scope: cfg.EmberOPSAudience,
				},
			})
		}
		uniSvc = university.New(university.Config{
			DB: pools.Web, Platform: university.NewFrappe(uc), WebhookSecret: cfg.UniversityWebhookSecret, Keep: cfg.VordSyncKeep, Log: log,
			CloseTask: func(ctx context.Context, orgID, assignerID, documentID string) error {
				return docsSvc.SetFieldAsRule(ctx, orgID, docs.RuleActor{PrincipalID: assignerID}, documentID, docs.Col("status"), docs.StatusDone)
			},
		})
		// A finished course files its certificate on the person's profile: a PDF document that owns the stored file, the person given view, and the
		// profile document added through the scheduling service (the same calls hearthctl person-document makes).
		uniSvc.SetCertificateFiler(func(ctx context.Context, c university.CertFile) (string, error) {
			actor, err := azSvc.SubjectsFor(ctx, c.OrgID, c.ActorID)
			if err != nil {
				return "", err
			}
			doc, err := docsSvc.Create(ctx, c.OrgID, actor, docs.CreateParams{Kind: docs.KindPDF, Title: c.Name, BodyFormat: docs.FormatPlain})
			if err != nil {
				return "", err
			}
			up, err := filesSvc.Upload(ctx, c.OrgID, c.ActorID, c.Filename, "application/pdf", int64(len(c.PDF)), bytes.NewReader(c.PDF))
			if err != nil {
				return "", err
			}
			if err := docsSvc.Attach(ctx, c.OrgID, actor, doc.ID, up.ID); err != nil {
				return "", err
			}
			if err := azSvc.Grant(ctx, c.OrgID, core.Ref{Type: core.EntityDocument, ID: doc.ID},
				core.Subject{Kind: core.SubjectPrincipal, ID: c.PersonID}, core.AccessView, c.ActorID); err != nil {
				return "", err
			}
			if _, err := schedSvc.AddDocument(ctx, c.OrgID, c.ActorID, c.PersonID, schedule.Document{Name: c.Name, Description: c.Description, FileKey: doc.ID}); err != nil {
				return "", err
			}
			return doc.ID, nil
		})
		log.Info("university enabled", "platform", cfg.UniversityURL.String())
	} else if cfg.UniversityURL != nil {
		log.Warn("HEARTH_UNIVERSITY_URL is set but there is no token endpoint (single sign-on is off and HEARTH_UNIVERSITY_TOKEN_URL is not set), so the University stays off")
	}
	// The Executive role in Vord follows Hearth's Executive org (internal/vordsync). On when HEARTH_VORD_SYNC_URL is set.
	var vordSyncSvc *vordsync.Service
	if cfg.VordSyncURL != "" {
		vordSyncSvc = vordsync.New(pools.Web, vordsync.Config{AdminURL: cfg.VordSyncURL, Realm: cfg.VordSyncRealm, Role: cfg.VordSyncRole,
			ClientID: cfg.VordSyncClientID, ClientSecret: cfg.VordSyncClientSecret, Keep: cfg.VordSyncKeep}, log)
		log.Info("vord role sync enabled", "realm", cfg.VordSyncRealm, "role", cfg.VordSyncRole)
	}
	machineSvc := machine.New(pools.Web, channelsSvc, cfg.PublicBaseURL.String(), log)
	apiSvc.WithMachine(machineSvc)
	if uniSvc != nil {
		// The required security training: a noon Alert to each person who still owes it, a roster in The Machine's channel, and a congratulation.
		courseURL := ""
		if cfg.UniversityPublicURL != "" {
			courseURL = cfg.UniversityPublicURL + "/lms/courses/" + university.RequiredCourse
		}
		uniSvc.SetTraining(university.Training{Alerts: notifySvc, CourseURL: courseURL, Say: machineSvc.Say})
		machineSvc.SetTrainer(uniSvc)
	}
	machineSvc.OnPost(func(channelID string) {
		hub.Publish(realtime.ChannelTopic(channelID), realtime.Event{Name: "message", Data: channelID})
	})
	mcpSrv.Add(apiSvc.MachineTools())
	// Archive and restore, comments, time, assigning and sites: the rest of what the app does.
	apiSvc.WithComments(channelsSvc)
	apiSvc.WithCalendar(set.Calendar)
	apiSvc.WithCalls(callsSvc)
	apiSvc.WithRemoteArchive(remoteArchive)
	if formsClient != nil {
		apiSvc.WithFormsApp(formsClient)
	}
	if socialClient != nil {
		apiSvc.WithSocialApp(socialClient)
	}
	if marketingClient != nil {
		apiSvc.WithMarketingApp(marketingClient)
	}
	apiSvc.WithMaint(set.Maint)
	apiSvc.WithAdmin(authSvc)
	apiSvc.WithBlocklist(blockSvc)
	apiSvc.WithScripts(scriptSvc)
	mailboxSvc := hmail.New(pools.Web, authSvc, box)
	if cfg.MoxIMAPHost != "" {
		// The mail server app is installed beside Hearth: its address is the mail server until an admin saves another. It reads on
		// IMAP 143 and sends on submission 587 inside the cluster, with no TLS on the pod network.
		mailboxSvc.SetDefault(hmail.Server{IMAPHost: cfg.MoxIMAPHost, IMAPPort: 143, IMAPSecurity: "none", SMTPHost: cfg.MoxSMTPHost, SMTPPort: 587, SMTPSecurity: "none"})
	}
	var mailFwd *mailforward.Forwarder
	if cfg.MailForwards != "" {
		// Addresses that land in someone else's inbox (info@hotloop.io into the helpdesk): Hearth reads each address's mailbox on the mail server and resends.
		var fwdRules []mailforward.Rule
		if err := json.Unmarshal([]byte(cfg.MailForwards), &fwdRules); err != nil {
			return fmt.Errorf("HEARTH_MAIL_FORWARDS is not a JSON list of {address, to}: %w", err)
		}
		if err := mailforward.Validate(fwdRules); err != nil {
			return err
		}
		fwdAdmin := moxadmin.New(cfg.MoxAdminURL, cfg.MoxAdminPassword)
		if cfg.MoxIMAPHost == "" || !fwdAdmin.On() {
			return errors.New("HEARTH_MAIL_FORWARDS needs the mail server: HEARTH_MOX_IMAP_HOST, HEARTH_MOX_SMTP_HOST, HEARTH_MOX_ADMIN_URL and HEARTH_MOX_ADMIN_PASSWORD")
		}
		mailFwd = &mailforward.Forwarder{Rules: fwdRules, Admin: fwdAdmin, Secret: cfg.MoxAdminPassword, Log: log,
			Mail: hmail.Server{IMAPHost: cfg.MoxIMAPHost, IMAPPort: 143, IMAPSecurity: "none", SMTPHost: cfg.MoxSMTPHost, SMTPPort: 587, SMTPSecurity: "none"}}
		const fwdLock int64 = 0x68656172_74685f66 // "hearth_f": one replica forwards at a time
		mailFwd.Exclusive = func(ctx context.Context) (func(), bool) {
			conn, err := pools.Web.Acquire(ctx)
			if err != nil {
				return nil, false
			}
			var got bool
			if err := conn.QueryRow(ctx, `SELECT pg_try_advisory_lock($1)`, fwdLock).Scan(&got); err != nil || !got {
				conn.Release()
				return nil, false
			}
			return func() {
				_, _ = conn.Exec(context.Background(), `SELECT pg_advisory_unlock($1)`, fwdLock)
				conn.Release()
			}, true
		}
		log.Info("mail forwards on", "addresses", len(fwdRules))
	}
	audSvc := audience.New(pools.Web)
	mailToolsSvc := mailtools.New(pools.Web, mailboxSvc, moxadmin.New(cfg.MoxAdminURL, cfg.MoxAdminPassword),
		mailtools.PeopleDirectory{DB: pools.Web, Teams: teamsSvc, Audience: audSvc}, authSvc, cfg.MoxDomain)
	if connectSvc != nil {
		// A mailbox moved over from Google Workspace or Microsoft 365 is filed into the person's mailbox on the company mail server.
		connectSvc.WithMailbox(mailImport{mailboxSvc})
	}
	// A matter's search reaches the mailboxes on the company's mail server, not only the mail Hearth keeps in its own tables.
	wsSvc.WithMail(matterMail{mailboxSvc})
	apiSvc.WithWorkspace(wsSvc)
	apiSvc.WithMailbox(mailboxSvc)
	archivekinds.Register(archivekinds.Deps{API: apiSvc, Plant: set.Plant, Teams: set.Teams, Rules: set.Rules, Views: set.Views,
		CRMViews: crmviews.New(pools.Web), Canvas: set.Canvas, Docs: set.Docs, CRM: crmSvc})
	apiSvc.WithHalyardOpen(func(person, name, data string) {
		hub.Publish(realtime.PersonTopic(person), realtime.Event{Name: name, Data: data})
	})
	mcpSrv.Add(apiSvc.AppTools())
	// The public API and the agent tools write documents through the same store
	// as the pages, so on the EmberOps back end their writes reach EmberOps.
	apiSvc.WithDocs(set.Docs)
	apiSvc.WithRich(collabEngine)
	mcpSrv.WithDocs(set.Docs)
	engine.UseDocs(set.Docs)
	if rs, ok := set.Rules.(rules.RunStore); ok && ops != nil {
		// Rules and what they decided live in EmberOPS; the engine, which runs
		// here on Hearth's events, reads and writes them there.
		engine.UseStore(set.Rules, rs)
	}
	// The assistant: a model the customer runs, answering with the same tools the connector serves, as the signed-in person. With no
	// endpoint set it is built but off, and its pages say so.
	aiClient := assistant.New(assistant.Config{BaseURL: cfg.AssistantBaseURL, Model: cfg.AssistantModel, EmbedModel: cfg.AssistantEmbedModel, ImageModel: cfg.AssistantImageModel, MediaBaseURL: cfg.AssistantMediaBaseURL, SpeechModel: cfg.AssistantSpeechModel, TranscribeModel: cfg.AssistantTranscribeModel, TranscribeURL: cfg.AssistantTranscribeURL, APIKey: cfg.AssistantAPIKey})
	aiAudit := func(ctx context.Context, orgID, actorID, action string, details map[string]any) error {
		return audit.Record(ctx, pools.Web, audit.Entry{OrgID: orgID, ActorID: actorID, Action: action, EntityType: "assistant", EntityID: orgID, After: details})
	}
	notebookSvc, err := notebook.New(aiClient, searchSvc, docsSvc, pools.Web, notebook.Audit(aiAudit))
	if notebookSvc != nil {
		notebookSvc.WithMail(mailboxSvc)
		// Warm now, and again every six hours: a model that has been idle a day is unloaded, and loading the chat model took 3.5 minutes cold.
		go func() {
			for {
				wctx, stop := context.WithTimeout(context.Background(), 8*time.Minute)
				notebookSvc.Warm(wctx)
				stop()
				time.Sleep(6 * time.Hour)
			}
		}()
	}
	if err != nil {
		return fmt.Errorf("notebook: %w", err)
	}
	mcpConnSvc := mcpconn.New(pools.Web)
	aiSvc, err := assistant.NewService(aiClient, mcpSrv, aiAudit)
	if err != nil {
		return fmt.Errorf("assistant: %w", err)
	}
	kbBase := ""
	if cfg.EmberOPSBackend() {
		kbBase = cfg.EmberOPSURL.String()
	}
	// CalDAV and CardDAV: a phone's calendar and contacts apps, signing in with app passwords, reading and writing through the same
	// stores the pages use.
	davPW := dav.NewPasswords(pools.Web)
	davShare, _ := set.Calendar.(calendar.Sharing)
	davServer := dav.New(pools.Web, davPW, set.Calendar, davShare, set.CRM, azSvc, log).WithBearer(apiSvc)
	site, err := web.New(web.Deps{
		KBBase:  kbBase,
		Mailbox: mailboxSvc, Assistant: aiSvc, Notebook: notebookSvc, AssistantKeySet: cfg.AssistantAPIKey != "", AssistantAudit: aiAudit,
		Pictures: pictureSyncer(vordSyncSvc), VordIssuer: cfg.OIDCIssuer, AvatarSecret: cfg.UniversityWebhookSecret,
		Ops: opsLister(ops), Docs: set.Docs, Files: filesSvc, Auth: authSvc, Views: set.Views, Channels: channelsSvc, Machine: machineSvc, University: uniSvc, UniversityURL: cfg.UniversityPublicURL, Notify: notifySvc, Push: pushSvc, Rules: set.Rules, Engine: engine, Time: set.Time, Maint: set.Maint, PM: pm, Plant: set.Plant, CRM: set.CRM, Sales: salesFor(ops == nil || cfg.EmberOPSCRMParties != "emberops", crmSvc), CRMViews: crmviews.New(pools.Web), Mail: mailSvc, Blocks: blockSvc, Workspace: wsSvc, MailSettings: mailSettings, OrgMailer: orgMailer, Calls: callsSvc, Meetings: meetSvc,
		Agents: agentsSvc, Connector: mcpSrv, Canvas: set.Canvas, API: apiSvc,
		Offline: offlineSvc, Search: searchSvc, OpsSearch: opsSearcher(ops), ThothSearch: thothSearcher(cfg), PublicSearch: pubsearch.NewFinder(pools.Web, pubsearch.DefaultSites()), SearchLabels: pgSearch, SearchOrigins: cfg.EmbedOrigins,
		Playground:   playground.New(pools.Web, azSvc, set.Plant, set.Docs, channelsSvc, set.Time, set.TimeOff),
		TimeOff:      set.TimeOff,
		Schedule:     schedSvc,
		People:       peopleSync,
		DeptRequests: set.DeptReqs,
		Teams:        set.Teams, Audit: auditSvc, SCIM: scimSvc, Authz: azSvc,
		CRMForms: crmFormsFor(formsClient), CRMMarketing: crmMarketingFor(pools, marketingClient), Audience: audSvc, MailTools: mailToolsSvc, Marketing: marketingClient, Remote: remoteArchive, Forms: formsClient, Social: socialClient, GitHub: github.NewService(pools.Web, githubSealer(box), nil), Tools: toolCards, PhoneURL: tools.PhoneBase(cfg.PhoneURL),
		Calendar: set.Calendar, DAV: davPW, DAVServer: davServer, Google: googleSvc, Microsoft: msSvc, Connect: connectSvc, MCPConn: mcpConnSvc, ReportAppr: reportappr.New(pools.Web, authSvc), DeptMetrics: deptmetrics.New(pools.Web), ReportRoll: reportroll.New(pools.Web, authSvc), MCPURL: strings.TrimSuffix(cfg.MCPPublicURL.String(), "/") + mcpserver.Path, MCPClientID: "hearth-mcp", MCPAudience: cfg.MCPAudience, MCPRole: cfg.MCPRequiredRole, Box: sealerOf(box),
		Queue: queue, Relay: relay, Hub: hub, Collab: collabEngine, Scripts: scriptSvc, SheetNotify: sheetNotify, Comments: commentSvc, Notes: quicknotes.New(pools.Web, azSvc), Sealed: sealed.New(pools.Web), Sites: sitesSvc, DLP: dlp.New(pools.Web), DeckQA: deckQASvc, DeckPub: deckPubSvc, SheetPub: sheetPubSvc, ESign: esignSvc, OIDC: oidcRP,
		OIDCName: cfg.OIDCName, HideLocalLogin: !cfg.LocalLoginForm,
		NotifyDB: pools.Web, WorkerOn: cfg.WorkerEnabled,
		Version:    cfg.Version,
		InboundKey: cfg.InboundKey, MailReady: relayMail.Configured(),
		BaseURL: strings.TrimSuffix(cfg.PublicBaseURL.String(), "/"), Log: log,
	})
	if err != nil {
		return fmt.Errorf("web: %w", err)
	}

	health := httpx.Health(
		httpx.Check{
			Name:  "postgres",
			Probe: func(r *http.Request) error { return pools.Probe(r.Context()) },
		},
		httpx.Check{
			// Optional: with the object store away, files fail and say so while sign-in, tasks, chat, the calendar, the CRM and the API go on.
			// It is still named in /readyz and fails /readyz/full, which the alert reads.
			Name:     "object-store",
			Optional: true,
			Probe:    func(r *http.Request) error { return store.Probe(r.Context()) },
			// /readyz reads the state Watch keeps, so a slow or away file store cannot make the readiness probe time out.
			Quick: func() error {
				if store.Available() {
					return nil
				}
				return errors.New("object store unreachable")
			},
		},
	)

	// Metrics. A registry made here and handed to what needs it, rather than a
	// package level default: a global registry is what makes two things in one
	// binary see each other's numbers.
	reg := metrics.New()
	reg.Gauge("hearth_jobs_ready", "Jobs waiting to be claimed.", func() float64 {
		return gaugeQuery(pools.Web,
			`SELECT count(*) FROM jobs WHERE claimed_at IS NULL AND run_after <= now()`)
	})
	reg.Gauge("hearth_jobs_claimed", "Jobs a worker is holding right now.", func() float64 {
		return gaugeQuery(pools.Web, `SELECT count(*) FROM jobs WHERE claimed_at IS NOT NULL`)
	})
	reg.Gauge("hearth_jobs_dead", "Jobs that gave up and are waiting for a person.", func() float64 {
		return gaugeQuery(pools.Web, `SELECT count(*) FROM jobs_dead`)
	})
	reg.Gauge("hearth_outbox_unpublished",
		"Events written and not yet handed to the queue. A number that climbs is a relay that has stopped.",
		func() float64 {
			return gaugeQuery(pools.Web, `SELECT count(*) FROM outbox WHERE published_at IS NULL`)
		})
	reg.Gauge("hearth_offline_undecided",
		"Queued actions from a phone waiting for somebody to answer a conflict.",
		func() float64 {
			return gaugeQuery(pools.Web,
				`SELECT count(*) FROM offline_ops WHERE status IN ('conflict','unknown')`)
		})
	reg.Gauge("hearth_sessions_active", "Sessions that have not expired.", func() float64 {
		return gaugeQuery(pools.Web, `SELECT count(*) FROM sessions WHERE expires_at > now()`)
	})

	// Rate limits, per replica and in memory. Generous for a person and tight
	// for the endpoints where one address making many attempts is the whole
	// attack. See internal/platform/httpx/ratelimit.go for what this is and is
	// not.
	signIn := httpx.NewLimiter(httpx.Limit{PerMinute: 10, Burst: 12})
	machines := httpx.NewLimiter(httpx.Limit{PerMinute: 600, Burst: 120})
	browsing := httpx.NewLimiter(httpx.Limit{PerMinute: 1200, Burst: 240})
	// Which address a limit is per. Empty HEARTH_TRUSTED_PROXIES, the default,
	// is the socket address, as it always was.
	proxies, err := httpx.ParseProxies(cfg.TrustedProxies)
	if err != nil {
		return fmt.Errorf("HEARTH_TRUSTED_PROXIES: %w", err)
	}
	if len(cfg.TrustedProxies) > 0 {
		log.Info("rate limits read X-Forwarded-For from these proxies", "proxies", cfg.TrustedProxies)
	}

	// The response headers, and the origin check that goes with them. Both are
	// built from the addresses this deployment already knows about: the site's
	// own origin, and the object store's, because files are handed to browsers
	// as presigned URLs pointing straight at it rather than proxied through
	// here, and a policy that does not name it blocks every attachment.
	guard := httpx.Security{
		HTTPS:      cfg.PublicBaseURL.Scheme == "https",
		Origin:     cfg.PublicBaseURL.Scheme + "://" + cfg.PublicBaseURL.Host,
		BlobOrigin: blobOrigin(cfg.S3PublicEndpoint, cfg.S3PublicUseSSL),
		// EmberOps and Thoth show this chat in a frame, so their addresses may frame the chat routes and nothing else.
		EmbedOrigins: cfg.EmbedOrigins,
		// The video meetings server a browser joins: its websocket and its https side.
		ConnectOrigins: liveKitOrigins(cfg.LiveKitURL),
	}

	siteHandler := site.Routes()
	if spaceSync != nil {
		siteHandler = kickSpaceSync(siteHandler, spaceSync)
		go keepSpacesInSync(ctx0, pools.Web, spaceSync, log)
	}

	mux := http.NewServeMux()
	// Explicit paths, so health does not shadow the site at "/".
	mux.Handle("GET /healthz", health)
	mux.Handle("GET /readyz", health)
	mux.Handle("GET /readyz/full", health)
	// Not behind the browsing limit: a scrape every fifteen seconds from a
	// monitoring system must never be the thing that gets throttled, and this
	// endpoint reads counters rather than the database.
	mux.Handle("GET /metrics", reg.Handler())
	// Halyard asks where to send a person to sign in with Vord before it has any sign-in at all, so this is public. It names the realm and the
	// client; it holds nothing a person could not read from the sign-in page.
	mux.HandleFunc("GET /halyard/config", func(w http.ResponseWriter, r *http.Request) {
		if cfg.HalyardAudience == "" || cfg.OIDCIssuer == "" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{"issuer": strings.TrimSuffix(cfg.OIDCIssuer, "/"), "client_id": "halyard"})
	})
	// The endpoints a machine talks to, each with its own budget so a runaway
	// integration cannot spend the sign-in budget.
	//
	// The origin check goes on the two routes a BROWSER posts to, and on
	// neither of the others. /inbound/mail, /mcp, /api/ and /scim/v2/ are
	// talked to by machines carrying a key or a token rather than by a page
	// carrying an ambient cookie, so there is no forgery to prevent and an
	// origin they have no reason to send would only refuse them.
	mux.Handle("POST /login", httpx.Limited(signIn, proxies.ByIPAndPath,
		guard.SameOrigin(authSvc.AssertionLogin(assertionV, authSvc.Middleware(siteHandler)))))
	mux.Handle("POST /inbound/mail", httpx.Limited(machines, proxies.ByIPAndPath, siteHandler))
	// The connector on the official SDK (internal/mcpserver): the protocol endpoint for
	// every method a client uses, and the discovery documents it reads first.
	// People sign in with Vord when HEARTH_MCP_AUDIENCE is set; agent tokens
	// work either way.
	var mcpVerifier *tokens.Verifier
	if cfg.MCPAudience != "" {
		v, err := tokens.New(ctx0, tokens.Config{Issuer: cfg.OIDCIssuer, Audience: cfg.MCPAudience})
		if err != nil {
			return fmt.Errorf("mcp: %w", err)
		}
		mcpVerifier = v
	}
	// Halyard, the mail client, signs in with Vord and sends the access token here as a bearer, on the same paths a Hearth API token takes.
	if cfg.HalyardAudience != "" && cfg.OIDCIssuer != "" {
		hv, err := tokens.New(ctx0, tokens.Config{Issuer: cfg.OIDCIssuer, Audience: cfg.HalyardAudience})
		if err != nil {
			return fmt.Errorf("halyard sign-in: %w", err)
		}
		vb := authSvc.NewVordBearer(hv, cfg.OIDCIssuer, []string{"halyard"}, auth.StaffRole)
		authSvc.UseVordBearer(vb)
		apiSvc.WithFederated(vb)
	}
	var hubVerifier *hubassert.Verifier
	if cfg.HubJWKSURL != "" {
		hubHTTP, err := hubassert.ClientWithCA(cfg.HubCAFile)
		if err != nil {
			return fmt.Errorf("mcp hub: %w", err)
		}
		v, err := hubassert.New(hubassert.Options{JWKSURL: cfg.HubJWKSURL, Audience: cfg.HubAudience, HTTP: hubHTTP})
		if err != nil {
			return fmt.Errorf("mcp hub: %w", err)
		}
		hubVerifier = v
	}
	mcpHandlers := mcpserver.New(mcpserver.Options{
		Connections: mcpConnSvc,
		Log:         log.With("surface", "mcp"), Verifier: mcpVerifier, Assertion: hubVerifier, PublicURL: cfg.MCPPublicURL,
		Issuer: strings.TrimSuffix(cfg.OIDCIssuer, "/"), RequiredRole: cfg.MCPRequiredRole,
		Agents: agentsSvc, Tools: mcpSrv, People: authSvc, Subjects: azSvc,
	}).Handlers()
	for pattern, h := range mcpHandlers {
		mux.Handle(pattern, httpx.Limited(machines, proxies.ByIPAndPath, h))
	}
	mux.Handle("/api/", httpx.Limited(machines, proxies.ByIP,
		authSvc.AssertionLogin(assertionV, authSvc.Middleware(siteHandler))))
	mux.Handle("/scim/v2/", httpx.Limited(machines, proxies.ByIP,
		http.StripPrefix("/scim/v2", scimSvc.Routes())))
	// The emoji pictures are static files that never change by name, and one open emoji picker asks for a screenful of them; they are
	// not browsing, and counting them would throttle the person (and everyone behind the same proxy) for opening the picker.
	browsingKey := func(r *http.Request) string {
		if strings.HasPrefix(r.URL.Path, "/emoji/") {
			return ""
		}
		return proxies.ByIP(r)
	}
	// The desktop client opens the editors and the one chat with the person's API token instead of a cookie; these are the paths that take it.
	editorPaths := editorBearerPaths
	mux.Handle("/", httpx.Limited(browsing, browsingKey,
		guard.SameOrigin(authSvc.BearerLogin(apiSvc, editorPaths, authSvc.AssertionLogin(assertionV, authSvc.Middleware(siteHandler))))))

	srv := &http.Server{
		Addr: cfg.Addr,
		// Outside in: a trace id first so every line below can carry it, then
		// the access log and panic recovery, then the security headers, then
		// the metrics counter, then the site. The order is the contract and it
		// is why this is one expression rather than five assignments.
		//
		// The headers sit INSIDE recovery on purpose. A panic that the recovery
		// middleware turns into a 500 is still a response rendered in somebody's
		// browser, and it should carry the same policy every other page does.
		Handler:           httpx.Trace(httpx.MiddlewareFrom(log, proxies)(guard.Headers(web.CollapseLeadingSlashes(reg.Middleware(mux))))),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       120 * time.Second,
		ErrorLog:          slog.NewLogLogger(log.Handler(), slog.LevelWarn),
	}

	// Shut down on SIGINT/SIGTERM. Kubernetes sends SIGTERM and then waits;
	// draining in-flight requests here is what makes a rollout not drop them.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	go sitesSvc.Keep(ctx, 10*time.Minute, log)
	// Notices the object store going away and coming back, so files fail fast while it is away and work again the moment it answers, with no restart.
	go store.Watch(ctx, 5*time.Second, log)
	if mailFwd != nil {
		go mailFwd.Run(ctx)
	}
	defer stop()

	// Background work runs in this process, under the same shutdown signal, so
	// a rolling deploy drains jobs instead of abandoning them mid-flight.
	var workerDone chan struct{}
	if cfg.WorkerEnabled {
		workerDone = make(chan struct{})
		go func() {
			defer close(workerDone)
			if err := worker.Run(ctx, pools.Listen); err != nil {
				log.Error("worker stopped with an error", "error", err)
			}
		}()
	} else {
		// Loud, because a deployment where nothing runs jobs looks completely
		// healthy from the outside while every notification and every index
		// update silently piles up.
		log.Warn("background work is DISABLED on this replica; " +
			"jobs will queue and nothing here will run them")
	}

	// The connectors pull on a timer, after the worker so a slow provider never delays a job. One replica at a time
	// holds the database lock for a pass.
	if connectSvc != nil && cfg.WorkerEnabled {
		every := cfg.ConnectorsEvery
		if every == 0 {
			every = 10 * time.Minute
		}
		go connectSvc.Run(ctx, every)
		log.Info("connectors scheduled", "every", every.String())
	}

	// The time clock's auto clock-out, and the EmberOPS copy of the schedule. Both are idempotent, so every replica may run them.
	if cfg.WorkerEnabled {
		go keepClockTidy(ctx, schedSvc, log)
		go keepCalendarReminders(ctx, calReminders, log)
		go keepTimeApproved(ctx, pools.Web, set.Time, log)
		if vordSyncSvc != nil {
			go keepPictures(ctx, authSvc, vordSyncSvc, cfg.OIDCIssuer, cfg.PublicBaseURL.String(), log)
		}
		go keepSignaturesReminded(ctx, esignSvc, log)
		go machineSvc.Run(ctx)
		go scriptSvc.Loop(ctx)
		go site.OfficeLoop(ctx)
		// A meeting whose room has sat empty for three minutes ends by itself, whoever started it and whatever became of them.
		go meetSvc.RunSweeper(ctx, time.Minute, 3*time.Minute)
		if uniSvc != nil {
			go keepUniversity(ctx, uniSvc, machineSvc, vordSyncSvc, cfg.UniversityAssigners, cfg.UniversityPoll, log)
		}
		go keepRetention(ctx, wsSvc, log)
		go keepBlankSwept(ctx, docsSvc, log)
		if schedSync != nil {
			go schedSync.ResyncLoop(ctx, schedSvc)
		}
	}

	// Schedule the recurring work: the due-soon sweep and everybody's digest.
	// After the worker is running, so the first sweep is picked up straight
	// away, and non-fatal because a deployment that refuses to boot over
	// tomorrow's digest is worse than one with no digest tomorrow.
	if cfg.WorkerEnabled {
		if err := fanout.StartAll(ctx); err != nil {
			log.Error("could not schedule recurring notifications", "error", err)
		}
		// And the maintenance sweep. Keyed, so restarting a replica does not
		// multiply it, and non-fatal for the same reason.
		if pm == nil {
			// EmberOPS generates the preventive work orders.
		} else if err := pm.StartAll(ctx); err != nil {
			log.Error("could not schedule the maintenance sweep", "error", err)
		}
		// And the tidy-up of settled offline operations. Unsettled ones are
		// never pruned, so a conflict nobody answered survives this entirely.
		if err := housekeeping.StartAll(ctx); err != nil {
			log.Error("could not schedule the offline tidy-up", "error", err)
		}
	}

	errCh := make(chan error, 1)
	go func() {
		log.Info("listening", "addr", cfg.Addr)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
			return
		}
		errCh <- nil
	}()

	select {
	case err := <-errCh:
		if err != nil {
			return fmt.Errorf("listen: %w", err)
		}
		return nil
	case <-ctx.Done():
		log.Info("shutdown signal received", "timeout", cfg.ShutdownTimeout)
	}

	// Deregister from the Hub first so it stops routing here, then drain.

	shutdownCtx, cancel := context.WithTimeout(context.Background(), cfg.ShutdownTimeout)
	defer cancel()

	if err := srv.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("shutdown: %w", err)
	}
	// Wait for the worker to finish what it had claimed. Bounded by the same
	// timeout, because a job that will not stop must not hold the pod open
	// past the grace period and be killed anyway.
	if workerDone != nil {
		select {
		case <-workerDone:
		case <-shutdownCtx.Done():
			log.Warn("worker did not drain within the shutdown timeout; " +
				"its in-flight jobs will be retried after their lease lapses")
		}
	}
	log.Info("stopped cleanly")
	return nil
}

// gaugeQuery answers one number for the metrics endpoint.
//
// A short deadline of its own, and zero when it cannot answer. A scrape that
// hangs takes the monitoring down with the thing it is monitoring, and a gauge
// that is briefly wrong is a much smaller problem than a /metrics that times
// out and makes every alert fire at once.
func gaugeQuery(db *pgxpool.Pool, sql string) float64 {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	var n float64
	if err := db.QueryRow(ctx, sql).Scan(&n); err != nil {
		return 0
	}
	return n
}

// workerID names this replica in claimed_by, so an operator looking at a stuck
// job can tell which pod is holding it. The hostname is the pod name in
// Kubernetes, which is exactly the identifier they would go on to use.
func workerID() string {
	host, err := os.Hostname()
	if err != nil || host == "" {
		return "worker"
	}
	return host
}

// blobOrigin turns the browser-facing object store address into an origin the
// content policy can name.
//
// The configured value is a host and optional port with no scheme, because that
// is the shape the S3 client wants. A policy needs the scheme, and it has to be
// the same scheme the presigned URL will carry or the browser treats it as a
// different origin and blocks the fetch.
func blobOrigin(endpoint string, useSSL bool) string {
	if endpoint == "" {
		return ""
	}
	if useSSL {
		return "https://" + endpoint
	}
	return "http://" + endpoint
}

func newLogger(cfg *config.Config) *slog.Logger {
	var level slog.Level
	if err := level.UnmarshalText([]byte(cfg.LogLevel)); err != nil {
		level = slog.LevelInfo
	}
	opts := &slog.HandlerOptions{Level: level}

	var h slog.Handler
	if cfg.LogFormat == "text" {
		h = slog.NewTextHandler(os.Stdout, opts)
	} else {
		h = slog.NewJSONHandler(os.Stdout, opts)
	}
	return slog.New(h).With("service", "hearth")
}

// oidcScopes is the sign-in's scope list. With the EmberOPS back end it adds
// the Vord client scope that puts the EmberOPS audience on the person's access
// token, so EmberOPS's emberops_vord addon accepts it as theirs.
func oidcScopes(cfg *config.Config) []string {
	scopes := cfg.OIDCScopes
	if !cfg.EmberOPSBackend() {
		return scopes
	}
	if len(scopes) == 0 {
		scopes = []string{"openid", "profile", "email"}
	}
	want := []string{cfg.EmberOPSAudience}
	// The same access token also searches Thoth for the person, so it carries Thoth's audience too.
	if cfg.ThothURL != "" && cfg.ThothAudience != "" {
		want = append(want, cfg.ThothAudience)
	}
	out := append([]string(nil), scopes...)
	for _, w := range want {
		have := false
		for _, sc := range out {
			if sc == w {
				have = true
			}
		}
		if !have {
			out = append(out, w)
		}
	}
	return out
}

// kickSpaceSync asks for a copy of Hearth's space structure into EmberOPS after
// any write by a signed-in person. Departments, grants, managers and members
// are changed from many pages, and a copy that waited for each of them to say so
// would miss one; the sync itself is debounced and does nothing when nothing
// changed.
func kickSpaceSync(next http.Handler, sync *stores.SpaceSync) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		next.ServeHTTP(w, r)
		switch r.Method {
		case http.MethodGet, http.MethodHead, http.MethodOptions:
			return
		}
		if id := auth.From(r.Context()); id != nil {
			sync.Kick(id.OrgID)
		}
	})
}

// keepSpacesInSync copies the space structure at startup and every few minutes,
// which catches whatever a write path did not announce.
func keepSpacesInSync(ctx context.Context, db *pgxpool.Pool, sync *stores.SpaceSync, log *slog.Logger) {
	run := func() {
		// A playground is somebody's sandbox, not a company: EmberOps has one org per site and no counterpart for it, and its
		// spaces carry the names of the real org's ("A space called 'Engineering' already exists"), so every sync of one failed.
		rows, err := db.Query(ctx, `SELECT id::text FROM orgs WHERE playground_of IS NULL`)
		if err != nil {
			log.Warn("emberops: space sync could not list orgs", "error", err)
			return
		}
		var orgs []string
		for rows.Next() {
			var id string
			if rows.Scan(&id) == nil {
				orgs = append(orgs, id)
			}
		}
		rows.Close()
		for _, o := range orgs {
			cctx, cancel := context.WithTimeout(ctx, time.Minute)
			if err := sync.Sync(cctx, o); err != nil {
				log.Warn("emberops: space sync failed", "org", o, "error", err)
			}
			cancel()
		}
	}
	run()
	t := time.NewTicker(5 * time.Minute)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			run()
		}
	}
}

// keepCalendarReminders tells people their events are about to start, every minute. A note already written is never written again, so every replica may run it.
func keepCalendarReminders(ctx context.Context, rem *calendar.Reminders, log *slog.Logger) {
	t := time.NewTicker(time.Minute)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			c, cancel := context.WithTimeout(ctx, 50*time.Second)
			began := time.Now()
			n, err := rem.Run(c, began)
			took := time.Since(began)
			if err != nil {
				log.WarnContext(ctx, "calendar reminders", "error", err, "ms", took.Milliseconds())
			}
			// one line a minute: what rang, what the event store listed and dropped, and how long the tick took
			if n > 0 || rem.SourceStats() != "" || took > 5*time.Second {
				log.InfoContext(ctx, "calendar reminders tick", "told", n, "source_events", rem.SourceEvents(), "source", rem.SourceStats(), "ms", took.Milliseconds())
			}
			cancel()
		}
	}
}

// keepClockTidy clocks out people still clocked in once their shift's auto clock-out has passed, and sends the shift alarms, every minute.
func keepClockTidy(ctx context.Context, svc *schedule.Service, log *slog.Logger) {
	t := time.NewTicker(time.Minute)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			c, cancel := context.WithTimeout(ctx, 50*time.Second)
			if n, err := svc.AutoClockOut(c, time.Now()); err != nil {
				log.WarnContext(ctx, "auto clock-out", "stopped", n, "error", err)
			}
			if n, err := svc.SendAlarms(c, time.Now()); err != nil {
				log.WarnContext(ctx, "shift alarms", "sent", n, "error", err)
			}
			cancel()
		}
	}
}

// keepTimeApproved approves the waiting time of everybody whose time approves itself, a minute after start and then every five
// minutes, so no way time arrives or returns to waiting leaves a salaried person's entry in anybody's queue. Idempotent, so every
// replica may run it.
func keepTimeApproved(ctx context.Context, db *pgxpool.Pool, store timelog.Store, log *slog.Logger) {
	t := time.NewTimer(time.Minute)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			c, cancel := context.WithTimeout(ctx, 4*time.Minute)
			n, err := timelog.SweepAutoApprove(c, db, store, time.Now())
			cancel()
			if err != nil {
				log.WarnContext(ctx, "auto-approve sweep", "approved", n, "error", err)
			} else if n > 0 {
				log.InfoContext(ctx, "auto-approve sweep", "approved", n)
			}
			t.Reset(5 * time.Minute)
		}
	}
}

// keepRetention applies every organisation's retention policies a few minutes after start and then every six hours. A sweep only
// archives what is past its policy and not under a legal hold, and archiving is idempotent, so every replica may run it.
func keepRetention(ctx context.Context, svc *workspace.Service, log *slog.Logger) {
	t := time.NewTimer(3 * time.Minute)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			c, cancel := context.WithTimeout(ctx, 5*time.Minute)
			if n, err := svc.SweepAll(c); err != nil {
				log.WarnContext(ctx, "retention sweep", "archived", n, "error", err)
			} else if n > 0 {
				log.InfoContext(ctx, "retention sweep", "archived", n)
			}
			cancel()
			t.Reset(6 * time.Hour)
		}
	}
}

// keepBlankSwept archives the empty Documents, Sheets and decks nobody has had open for a few hours, every 15 minutes. The editors
// archive their own on the way out; this catches a browser that closed first. Archiving is idempotent, so every replica may run it.
func keepBlankSwept(ctx context.Context, svc *docs.Service, log *slog.Logger) {
	t := time.NewTicker(15 * time.Minute)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			c, cancel := context.WithTimeout(ctx, 2*time.Minute)
			if n, err := svc.SweepBlank(c, docs.BlankGrace); err != nil {
				log.WarnContext(ctx, "empty file sweep", "archived", n, "error", err)
			} else if n > 0 {
				log.InfoContext(ctx, "empty file sweep", "archived", n)
			}
			cancel()
		}
	}
}

// salesFor is the sales side of the CRM, which only exists on Postgres: a deal
// is a row pointing at a company row, so a deployment that keeps its data in
// EmberOps has no sales pages rather than half of them.
func salesFor(postgres bool, svc *crm.Service) crm.Sales {
	if !postgres {
		return nil
	}
	return svc
}

// sealerOf hands the web layer the secret box, or a true nil when there is none: a nil *secret.Box inside an
// interface is not nil, and the chat webhook code tests for nil before storing anything.
// githubSealer is the same box as a sealer the GitHub connection takes, or a true nil when there is none.
func githubSealer(b *secret.Box) github.Sealer {
	if b == nil {
		return nil
	}
	return b
}

func sealerOf(b *secret.Box) connect.Sealer {
	if b == nil {
		return nil
	}
	return b
}

// opsLister hands the web layer the EmberOps client for the CRM panel, or a true nil when there is none: a nil
// *emberops.Client inside the interface is not nil, and the web layer tests for nil before reading.
// opsSearcher is the EmberOps search for the top bar, or a true nil when this install has no EmberOps.
func opsSearcher(c *emberops.Client) usearch.OpsFinder {
	if c == nil {
		return nil
	}
	return c
}

// thothSearcher is the Thoth search for the top bar, or a true nil when this install has no Thoth.
func thothSearcher(cfg *config.Config) usearch.ThothFinder {
	if c := thothsearch.New(cfg.ThothURL); c != nil {
		return c
	}
	return nil
}

func opsLister(c *emberops.Client) crmops.Lister {
	if c == nil {
		return nil
	}
	return c
}

// crmMarketingFor is the contact page's Mautic panel, or a true nil when Mautic is not connected.
func crmMarketingFor(pools *pg.Pools, c *mautic.Client) *crmmarketing.Service {
	if c == nil {
		return nil
	}
	return crmmarketing.New(pools.Web, c)
}

// crmFormsFor is the contact page's form responses, or a true nil when Formbricks is not connected.
func crmFormsFor(c *forms.Client) *crmforms.Service {
	if c == nil || !c.Enabled() {
		return nil
	}
	return crmforms.New(c)
}

// mailImport files imported mail into a person's mailbox on the company mail server, and says so plainly when they have none yet.
type mailImport struct{ m *hmail.Service }

func (i mailImport) Append(ctx context.Context, org, principal, folder string, raw []byte, when time.Time, seen bool) error {
	err := i.m.Append(ctx, org, principal, folder, raw, when, seen)
	if errors.Is(err, hmail.ErrNoMailbox) || errors.Is(err, hmail.ErrNotConfigured) {
		return connect.ErrNoMailbox
	}
	return err
}

// plantFolders lets the connectors make folders in Hearth's plant tree and share them, for an imported drive. It takes the store
// set's plant store, so with EmberOps behind Hearth the folders and their access are copied to EmberOps as the pages' are.
type plantFolders struct{ p plant.Store }

func (f plantFolders) CreateFolder(ctx context.Context, orgID string, actor core.Subjects, name string, parentID *string) (string, error) {
	sp, err := f.p.CreateSpace(ctx, orgID, actor, name, plant.KindFolder, parentID)
	if err != nil {
		return "", err
	}
	return sp.ID, nil
}

func (f plantFolders) ShareFolder(ctx context.Context, orgID string, actor core.Subjects, folderID, personID, level string) error {
	return f.p.Delegate(ctx, orgID, actor, folderID, personID, core.AccessLevel(level), nil)
}

// matterMail lets a matter's search ask every folder of a person's mailbox on the company's mail server for the messages with its words. A person
// with no mailbox, or an install with no mail server yet, has no mail to find, which is an empty answer and not an error.
type matterMail struct{ m *hmail.Service }

func (a matterMail) SearchMail(ctx context.Context, orgID, principalID, text string, from, to time.Time, limit int) ([]workspace.MailHit, error) {
	found, err := a.m.SearchAll(ctx, orgID, principalID, text, from, to, limit)
	switch {
	case errors.Is(err, hmail.ErrNoMailbox), errors.Is(err, hmail.ErrNotConfigured):
		return nil, nil
	case err != nil:
		return nil, err
	}
	var out []workspace.MailHit
	for _, f := range found {
		out = append(out, workspace.MailHit{ID: f.Folder + "/" + strconv.FormatUint(uint64(f.UID), 10), From: f.From, Subject: f.Subject, When: f.Date})
	}
	return out, nil
}

// keepUniversity keeps the University honest: the people who may always assign are assigners (a person who had not signed in yet
// when the process started is picked up on the next pass), and every few minutes the learning platform is asked who has finished.
// Both are idempotent, so every replica may run them.
func keepUniversity(ctx context.Context, svc *university.Service, m *machine.Service, vs *vordsync.Service, assigners []string, every time.Duration, log *slog.Logger) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		orgs, err := svc.Orgs(ctx)
		if err != nil {
			log.Warn("university: orgs", "error", err)
		}
		for _, org := range orgs {
			if err := svc.SeedAssigners(ctx, org, assigners); err != nil {
				log.Warn("university: assigners", "error", err)
			}
			if vs != nil {
				if _, err := vs.Run(ctx, org); err != nil {
					log.Warn("vordsync: Executive role", "error", err)
				}
			}
			if _, err := svc.EnsureTrainingAdmins(ctx, org); err != nil {
				log.Warn("university: training admins", "error", err)
			}
			if err := m.EnsureTrainingJob(ctx, org); err != nil {
				log.Warn("university: The Machine's training job", "error", err)
			}
		}
		if err := svc.Poll(ctx); err != nil {
			log.Warn("university: poll", "error", err)
		}
		// Who has finished the required security training, congratulated once. Quiet when it fails; the next pass tries again.
		_ = svc.SweepAllTraining(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// keepPictures makes every person's Vord identity carry the address of their Hearth picture, and carry nothing when they have none. It is how
// pictures set before this existed reach Vord, how a Vord write that failed gets retried, and how the picture claim stays right if somebody
// edits the attribute by hand. Writing is a no-op when Vord already agrees.
func keepPictures(ctx context.Context, as *auth.Service, vs *vordsync.Service, issuer, base string, log *slog.Logger) {
	t := time.NewTicker(10 * time.Minute)
	defer t.Stop()
	for {
		people, err := as.VordPeople(ctx, issuer)
		if err != nil {
			log.Warn("pictures: people", "error", err)
		}
		changed := 0
		for _, p := range people {
			addr := ""
			if p.HasPicture {
				if addr, err = vordsync.PictureAddress(base, p.Subject); err != nil {
					continue
				}
			}
			ch, err := vs.SetPicture(ctx, p.Email, addr)
			if err != nil {
				log.Warn("pictures: Vord", "error", err)
				break
			}
			if ch {
				changed++
			}
		}
		if changed > 0 {
			log.Info("pictures: Vord brought in step with Hearth", "changed", changed)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// liveKitOrigins is the meetings server's address as a page's connect-src names it: the websocket and the https side of the same host.
func liveKitOrigins(raw string) []string {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return nil
	}
	return []string{"wss://" + u.Host, "https://" + u.Host}
}

// keepSignaturesReminded sends the automatic eSignature reminders (72 hours after the request, then every 3 days, up to 9 days), checked every 15 minutes.
func keepSignaturesReminded(ctx context.Context, svc *esign.Service, log *slog.Logger) {
	t := time.NewTicker(15 * time.Minute)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			if n, err := svc.RemindDue(ctx); err != nil {
				log.Warn("esign reminders", "error", err)
			} else if n > 0 {
				log.Info("esign reminders sent", "count", n)
			}
		}
	}
}

// pictureSyncer is the Vord service as the picture writer, or nothing at all: a nil *Service must not become a non-nil interface.
func pictureSyncer(vs *vordsync.Service) web.PictureSyncer {
	if vs == nil {
		return nil
	}
	return vs
}

// editorBearerPaths are the paths that take a person's API token or Vord access token in place of a cookie, for the desktop client. The Documents editor
// also asks for the comments on the file, the spelling dictionary, the building blocks and the scripts of the file, and a path left off this list answers
// those with the sign-in page, which the editor reads as "your sign-in ended" and stops editing (a new document opened from an assistant in Halyard showed it).
var editorBearerPaths = []string{"/write/", "/sheets/", "/slides/", "/collab/", "/documents/", "/events", "/search/", "/files/", "/chat",
	"/comments/", "/dictionary.json", "/doc-blocks.json", "/scripts/",
	// the calendar page and everything it posts to: add, change and delete an event (this one, the following, all), answer an invitation, find a time
	// (/calendar/freebusy), colours, sharing and the executive views. A write method still needs a write token, and every call acts as the token's owner only.
	"/calendar",
	// the person's time zone: Halyard reads it on every calendar sync and reports its computer's once (GET and POST; a write still needs a write token)
	"/app/zone", "/settings/timezone"}
