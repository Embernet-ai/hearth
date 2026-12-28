// Package config loads every setting from the environment exactly once, at
// startup, and fails loudly if anything required is missing.
//
// Failing at boot is the whole point. The predecessor system had a class of bug
// where a missing or wrong value produced a process that started, reported
// healthy, and then did the wrong thing silently: a queue name used as a queue
// URL, an object-store client with no endpoint policy, a mail transport with no
// authentication. Every one of those was a value that was absent or wrong at
// startup and never checked.
package config

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/Embernet-ai/hearth/internal/platform/blob"
)

// Config is the whole configuration surface. There is no global, and nothing
// reads os.Getenv outside this package.
type Config struct {
	Env             string
	Addr            string
	PublicBaseURL   *url.URL
	ShutdownTimeout time.Duration
	LogLevel        string
	LogFormat       string

	// DatabaseURL is the Postgres DSN. Required: there is no useful behaviour
	// without it, so the process refuses to start rather than coming up and
	// failing on the first request.
	DatabaseURL string

	// Object storage. S3Endpoint is how this process reaches it;
	// S3PublicEndpoint is how a BROWSER does. They are not interchangeable and
	// in production they must differ. See internal/platform/blob.
	S3Endpoint       string
	S3PublicEndpoint string
	S3AccessKey      string
	S3SecretKey      string
	S3Bucket         string
	// S3Region is what requests are signed for. Empty keeps the store
	// client's default, us-east-1, which is what MinIO answers to. Garage
	// refuses a request signed for any region but its own, so it must be set
	// to Garage's (the chart reads it from Garage's key Secret).
	S3Region string
	S3UseSSL bool
	// S3PathStyle forces /bucket/key addressing. Left off, the client picks per
	// endpoint: virtual-host style for AWS, path style for everything else.
	S3PathStyle    bool
	S3PublicUseSSL bool

	// StorageBackend is which object store backs Hearth: garage (the default,
	// our own S3-compatible store), s3 (any other S3-compatible store), azure
	// (Azure Blob Storage) or gcs (Google Cloud Storage). The S3 settings above
	// apply to garage and s3; the ones below to azure and gcs.
	StorageBackend string
	// AzureAccount, AzureKey and AzureEndpoint: the storage account, its shared
	// key, and the blob service URL when it is not the public Azure cloud.
	AzureAccount  string
	AzureKey      string
	AzureEndpoint string
	// GCSCredentialsJSON is a service account key. Empty uses the environment's
	// application default credentials. GCSEndpoint points at an emulator.
	GCSCredentialsJSON string
	GCSEndpoint        string

	// Background work. The worker runs inside this binary rather than as a
	// second image, because two images is two builds, two deploys, and two
	// chances for the running versions to disagree about what a payload means.
	//
	// The flag exists so a replica can be told not to run jobs, which is how a
	// deployment scales the web tier without multiplying the workers. It is on
	// by default: a deployment that quietly processes nothing looks healthy
	// from the outside and is the worst possible default.
	WorkerEnabled     bool
	WorkerConcurrency int
	WorkerLease       time.Duration

	// Search. OpenSearch is OPTIONAL, and that is a design decision rather than
	// a convenience: Postgres full text is the floor and it cannot be down
	// while the application is up. With no cluster configured the product still
	// searches, and a small deployment does not have to run a JVM.
	OpenSearchURL      string
	OpenSearchIndex    string
	OpenSearchUsername string
	OpenSearchPassword string

	// Email, through the estate's own relay. OPTIONAL: with no host, nothing
	// is sent and the inbox still works. A transactional email provider is a
	// hyperscaler with a nicer name, and it would hold a copy of every
	// notification anybody here ever received.
	// InboundKey authenticates the estate's MTA on the one endpoint a machine
	// talks to. Empty disables inbound mail entirely.
	InboundKey string

	// EncryptionKey seals the few values that must be read back rather than
	// hashed. Today that is one thing: a Google refresh token, which Google
	// needs verbatim months after issuing it.
	//
	// base64, 32 bytes decoded. Absent is a supported configuration and
	// disables the integrations that need it, rather than storing a long-lived
	// third-party credential in the clear.
	EncryptionKey string

	// VAPIDKeyFile is a P-256 private key in PEM that Web Push signs with
	// (HEARTH_VAPID_KEY_FILE). The chart mounts one from a Secret that survives
	// upgrades. Empty is the normal case for a Quadlet install: the key is made
	// once and kept in the database. PushSubject is the contact the browsers'
	// push services see, a mailto: or https: address (HEARTH_PUSH_SUBJECT);
	// empty means the public base URL.
	VAPIDKeyFile string
	PushSubject  string

	// Version is the release name this binary was deployed as.
	//
	// buildinfo deliberately reads Go's VCS stamps rather than ldflags so the
	// revision cannot drift from the commit. That is right and it does not
	// answer "which release is this", because a commit hash is not a release.
	//
	// The chart passes the image tag it used to pull the image, so this is the
	// name of the thing actually running rather than a string baked in at build
	// time and hoped about. Empty falls back to the revision.
	Version string

	// Google, per user. Empty disables it entirely.
	GoogleClientID     string
	GoogleClientSecret string
	AgentsSuggestOnly  bool
	SMTPHost           string
	SMTPFrom           string
	SMTPUsername       string
	SMTPPassword       string
	SMTPStartTLS       bool

	// Single sign-on. Generic OIDC: nothing here names a vendor, because an
	// identity provider is an identity provider. Optional, and local accounts
	// keep working whether or not it is configured.
	OIDCIssuer         string
	OIDCClientID       string
	OIDCClientSecret   string
	OIDCScopes         []string
	OIDCAllowedDomains []string
	// OIDCRequiredRoles gates sign-in on a role or group the provider asserts.
	// A domain says which company somebody is from; this says whether they
	// belong in this application, and on a shared identity provider those are
	// not the same question.
	OIDCRequiredRoles []string
	// OIDCRequiredOrg is the one Vord Organization whose members may sign in (EmberNet Work gives each tenant its own Hearth on a realm shared
	// by every tenant). The sign-in asks the provider for the scope organization:<alias>, which Keycloak refuses for a non-member, and a token
	// whose organization claim does not name it is refused here too. Empty: no organization is required.
	OIDCRequiredOrg string
	// BootstrapOrg, BootstrapOwnerEmail and BootstrapOwnerName make the organisation and its owner at start when there are no users, so a
	// fresh install is never left on the open /setup page for whoever finds it first. The owner has no usable local password: their first
	// single sign-on sign-in with that address adopts the account. All empty (the default) leaves first-run setup as it was.
	BootstrapOrg        string
	BootstrapOwnerEmail string
	BootstrapOwnerName  string
	// OIDCGuestRoles and OIDCGuestDomains admit somebody from outside the company as a guest: an identity that does
	// not pass the checks above, holds one of these roles, and has an address at one of these domains. A guest
	// reaches only what was shared with it. Both must be set; either empty means no guests.
	OIDCGuestRoles   []string
	OIDCGuestDomains []string
	// AssertionPublicKey and AssertionAudience turn on sign-in from the dashboard's signed assertion
	// (internal/auth/assertion.go): the dashboard's PKIX P-256 public key (PEM) and the audience,
	// tenant/service, a token must be made for. Both or neither.
	AssertionPublicKey string
	AssertionAudience  string
	// OIDCName is what the sign-in button calls the provider ("Vord"). Empty reads
	// "single sign-on", which is true of any provider.
	OIDCName string
	// LocalLoginForm is whether the sign-in page offers the email and password form
	// beside single sign-on. True by default, so an install that uses local
	// accounts keeps its form. An install whose only way in is the provider turns it
	// off and its door is the one button. It changes the page, not the accounts:
	// a local account that exists still signs in.
	LocalLoginForm bool

	// A business identity provider as a preset on the same sign-in: "microsoft" (Entra ID) or "google"
	// (Workspace). Empty is the generic path. See auth.OIDCConfig.
	OIDCProvider string
	// OIDCRoleMap gives a capability for a group or role in the token: claim=capability.
	OIDCRoleMap map[string]string
	// MicrosoftTenant is the Entra directory id, or "organizations". MicrosoftAllowedTenants narrows a
	// multi-tenant sign-in. GoogleHostedDomain is the Workspace domain.
	MicrosoftTenant         string
	MicrosoftAllowedTenants []string
	GoogleHostedDomain      string

	// The Microsoft 365 connectors' Entra app registration, delegated and per person. Empty disables them.
	MicrosoftClientID     string
	MicrosoftClientSecret string
	// The Marketing, Forms and Social areas call the apps an installation runs for them. Each needs an address and its
	// credentials; without them the area opens and says what to set. ToolsJSON is the Tools launcher's cards.
	MarketingURL, MarketingClientID, MarketingClientSecret string
	FormsURL, FormsAPIKey                                  string
	SocialURL, SocialAPIKey                                string
	ToolsJSON                                              string
	// PhoneURL is where Rung, the company phone, is. It adds the Rung card to Tools and turns a person's phone number into a call.
	PhoneURL string
	// ConnectorsEvery is how often the connectors pull. Zero means every ten minutes.
	ConnectorsEvery time.Duration

	// The assistant connector: people connecting an assistant to Hearth sign in with Vord
	// (internal/mcpserver). MCPAudience is the audience their access token
	// must carry -- the Vord client scope "hearth-mcp" -- and empty turns
	// person sign-in off (agent tokens keep working). MCPPublicURL is where
	// clients are told this resource lives; empty means PublicBaseURL.
	// MCPRequiredRole is the realm role a person needs to reach it at all.
	MCPAudience string
	// HalyardAudience is the audience Halyard's Vord access token carries (HEARTH_HALYARD_AUDIENCE, default hearth-halyard when Vord sign-in is on).
	HalyardAudience string
	MCPPublicURL    *url.URL
	MCPRequiredRole string
	// The assistant inside Hearth talks to a model the customer runs, over the OpenAI-compatible API. Empty AssistantBaseURL
	// turns it off and the page says so: there is no default and never a cloud one. AssistantAPIKey is optional.
	AssistantBaseURL string
	// Video meetings (the Video meetings Store app, LiveKit). All empty means meetings are off and the page says so.
	// LiveKitURL is the address a browser joins (wss://), LiveKitAPIURL the address Hearth calls (http://), and the key pair signs join tokens.
	LiveKitURL, LiveKitAPIURL, LiveKitAPIKey, LiveKitAPISecret, LiveKitDialIn string
	// Mox is the mail server app: Hearth fills in the mail settings from it, and manages its group addresses and aliases through its
	// admin API. MoxAdminURL is http://mox.ns.svc:1080, MoxAdminPassword the admin password, MoxDomain the mail domain.
	MoxIMAPHost, MoxSMTPHost, MoxAdminURL, MoxAdminPassword, MoxDomain string
	// MailForwards is a JSON list of {"address","to":[...]}: what arrives at each address is resent to the addresses in to (internal/mailforward).
	MailForwards string
	// AssistantImageModel is the model Documents draws pictures with, on the same server. Empty means no picture model.
	AssistantImageModel string
	// AssistantMediaBaseURL is where pictures and speech come from when that is not the chat server, and AssistantSpeechModel the model
	// that reads text aloud. Empty media base means the chat server's own root; empty speech model means the device's own voices.
	AssistantMediaBaseURL string
	AssistantSpeechModel  string
	// AssistantTranscribeModel is the model that writes meeting captions from audio, on the same media server.
	AssistantTranscribeModel string
	// AssistantTranscribeURL is the full address speech-to-text is asked at when that is a different server from the media one, for example a
	// whisper.cpp server at http://whisper.ns.svc:8080/inference. Empty means the media server's own /audio/transcriptions.
	AssistantTranscribeURL string
	// AssistantEmbedModel is the model the Notebook embeds with, on the same server.
	AssistantEmbedModel string
	AssistantModel      string
	AssistantAPIKey     string
	// The Fireball Hub is the third way in to that endpoint: it signs a person in at its own door and calls
	// /mcp as them with its own assertion (internal/hubassert). HubJWKSURL is the Hub core's key set
	// (HEARTH_HUB_JWKS_URL); empty turns it off. HubAudience is the name Hearth has in the Hub, hearth by default.
	HubJWKSURL string
	// HubCAFile is the PEM of the CA that signed the Hub core's certificate (HEARTH_HUB_CA_FILE), so the key set can be fetched over https
	// from the cluster's private CA; empty uses the system roots.
	HubCAFile   string
	HubAudience string

	// TrustedProxies are the addresses and ranges of the ingress or load balancer
	// in front of Hearth (HEARTH_TRUSTED_PROXIES). The rate limits key on the
	// client address in X-Forwarded-For only when the TCP peer is one of these.
	// Empty, the default, keys on the socket address as it always has.
	TrustedProxies []string
	// EmbedOrigins are the sites allowed to show Hearth's chat in a frame (HEARTH_EMBED_ORIGINS, comma separated, scheme and host).
	// EmberOps and Thoth show the one chat this way, so the EmberOps address and the University's public address are always
	// in the list when they are set. Only the chat routes are ever framed; every other page refuses it.
	EmbedOrigins []string

	// Backend selects where operational data lives. "postgres" (the default)
	// is the standalone product, unchanged. "emberops" keeps tasks, work
	// orders, documents, time and the rest in EmberOPS (Frappe/ERPNext) over
	// its REST API, and leaves what EmberOPS does not model (channels, mail,
	// sessions, tokens, the search index, audit) in Hearth's own Postgres.
	// See docs/emberops-backend.md.
	Backend string
	// EmberOPSURL is the site root, e.g. https://ops.example.com.
	EmberOPSURL *url.URL
	// EmberOPSInternalURL is where server calls to EmberOPS go when it runs in the same cluster (its Service, e.g.
	// http://emberops-web.emberops-next.svc:8000), so they never leave through the public edge and come back. Nil sends them to
	// EmberOPSURL. Links a person follows always use EmberOPSURL.
	EmberOPSInternalURL *url.URL
	// EmberOPSAudience is the audience a Vord token must carry for EmberOPS's
	// emberops_vord addon to accept it. A signed-in person's token is requested
	// with it, so their own permissions apply in EmberOPS.
	EmberOPSAudience string
	// ThothURL is the Thoth help desk's site root (HEARTH_THOTH_URL). With it the top bar's unified search asks Thoth as the person, and the
	// sign-in asks Vord for ThothAudience (HEARTH_THOTH_AUDIENCE, default thoth-api) on the same access token. Empty means no Thoth.
	ThothURL      string
	ThothAudience string
	// EmberOPSClientID and EmberOPSClientSecret are a Vord service client
	// (client credentials) mapped to a Frappe service user. Used only where no
	// person is present: importers, rules, scheduled work.
	EmberOPSClientID     string
	EmberOPSClientSecret string
	// EmberOPSCacheTTL bounds the shared cache for slow-changing reads.
	EmberOPSCacheTTL time.Duration
	// EmberOPSTimezone is the EmberOPS site's time zone. Frappe stores naive
	// local datetimes, so Hearth's UTC instants are converted to and from it.
	EmberOPSTimezone *time.Location
	// EmberOPSCurrencyPerCent is the value of one cent in the site's currency:
	// Hearth keeps money in cents, ERPNext in currency units. 0.01 for dollars.
	EmberOPSCurrencyPerCent float64
	// EmberOPSCRMParties is where companies and contacts live in emberops mode:
	// postgres (the default, which keeps the sales side) or emberops (which
	// turns it off). Set with HEARTH_EMBEROPS_CRM_PARTIES.
	EmberOPSCRMParties string
	// University is EmberNet University's link to the learning platform (Frappe LMS inside EmberOps). UniversityURL is the
	// EmberOps site the platform runs on, UniversityClientID and UniversityClientSecret are a Vord service client allowed to enroll
	// people there, and UniversityWebhookSecret signs the message the platform sends when someone finishes a course.
	// UniversityAssigners are the emails that may always assign training. Empty means the University page is not served.
	UniversityURL          *url.URL
	UniversityClientID     string
	UniversityClientSecret string
	// UniversityTokenURL is the token endpoint the service client signs in at. Empty means the single sign-on provider's.
	UniversityTokenURL string
	// UniversityPoll is how often the learning platform is asked who has finished. Five minutes unless set with HEARTH_UNIVERSITY_POLL.
	UniversityPoll          time.Duration
	UniversityWebhookSecret string
	UniversityAssigners     []string
	// VordSync keeps one Vord realm role (default fireball-executive) in step with Hearth's Executive org. VordSyncURL is Vord's base (https://host/id),
	// VordSyncClientID and VordSyncClientSecret a service client that may change role mappings, VordSyncKeep emails never removed from the role.
	// Empty URL means it is off.
	VordSyncURL, VordSyncClientID, VordSyncClientSecret, VordSyncRealm, VordSyncRole string
	VordSyncKeep                                                                     []string
	// UniversityPublicURL is where people open the courses, e.g. https://university.example.com.
	UniversityPublicURL string
}

// Backend names.
const (
	BackendPostgres = "postgres"
	BackendEmberOPS = "emberops"
)

// EmberOPSBackend reports whether operational data is stored in EmberOPS.
func (c *Config) EmberOPSBackend() bool { return c.Backend == BackendEmberOPS }

// Load reads the environment and returns a validated Config, or every error it
// found at once.
//
// Collecting all errors rather than returning the first is deliberate. An
// operator fixing a deployment wants the whole list, not one missing variable
// per restart.
func Load() (*Config, error) {
	var errs []error
	fail := func(format string, args ...any) {
		errs = append(errs, fmt.Errorf(format, args...))
	}

	cfg := &Config{
		Env:       envOr("HEARTH_ENV", "development"),
		Addr:      envOr("HEARTH_ADDR", ":8080"),
		LogLevel:  envOr("HEARTH_LOG_LEVEL", "info"),
		LogFormat: envOr("HEARTH_LOG_FORMAT", "json"),
	}

	switch cfg.Env {
	case "development", "staging", "production":
	default:
		fail("HEARTH_ENV must be development, staging, or production, got %q", cfg.Env)
	}

	switch cfg.LogFormat {
	case "json", "text":
	default:
		fail("HEARTH_LOG_FORMAT must be json or text, got %q", cfg.LogFormat)
	}

	// The public base URL is required and must be absolute. The predecessor
	// hardcoded http://localhost:{port} into every browser-facing URL it
	// generated, which is dead on any real hostname and produced links that
	// only failed once a user clicked them.
	raw := os.Getenv("HEARTH_PUBLIC_BASE_URL")
	switch {
	case raw == "":
		fail("HEARTH_PUBLIC_BASE_URL is required (e.g. https://hearth.example.com)")
	default:
		u, err := url.Parse(raw)
		switch {
		case err != nil:
			fail("HEARTH_PUBLIC_BASE_URL is not a valid URL: %w", err)
		case u.Scheme != "http" && u.Scheme != "https":
			fail("HEARTH_PUBLIC_BASE_URL must be http or https, got %q", u.Scheme)
		case u.Host == "":
			fail("HEARTH_PUBLIC_BASE_URL has no host: %q", raw)
		default:
			u.Path = strings.TrimSuffix(u.Path, "/")
			cfg.PublicBaseURL = u
		}
	}

	cfg.DatabaseURL = os.Getenv("HEARTH_DATABASE_URL")
	switch {
	case cfg.DatabaseURL == "":
		fail("HEARTH_DATABASE_URL is required (e.g. postgres://user:pass@host:5432/hearth)")
	case !strings.HasPrefix(cfg.DatabaseURL, "postgres://") &&
		!strings.HasPrefix(cfg.DatabaseURL, "postgresql://"):
		// A DSN in libpq keyword form also works, but accepting it silently
		// hides the far commoner mistake of pasting a hostname or a JDBC URL.
		fail("HEARTH_DATABASE_URL must start with postgres:// or postgresql://")
	}

	loadStorage("HEARTH_", cfg, fail)

	// THE guard. In production these must differ.
	//
	// If the public endpoint equals the in-cluster one, every presigned URL
	// handed to a browser points at a hostname the browser cannot resolve. The
	// URL is cryptographically valid, the request never arrives, and nothing
	// appears in any log because no server is ever contacted. That is exactly
	// how the predecessor shipped a build where every upload succeeded and
	// every download was dead, and it went unnoticed because uploads report
	// success either way.
	if (cfg.StorageBackend == "garage" || cfg.StorageBackend == "s3") &&
		cfg.Env == "production" && cfg.S3Endpoint == cfg.S3PublicEndpoint {
		fail("HEARTH_S3_PUBLIC_ENDPOINT must differ from HEARTH_S3_ENDPOINT in production: " +
			"presigned URLs are handed to browsers and must not point at an in-cluster address")
	}

	cfg.WorkerEnabled = envBool("HEARTH_WORKER_ENABLED", true)
	cfg.WorkerConcurrency = envInt("HEARTH_WORKER_CONCURRENCY", 4)
	if cfg.WorkerConcurrency < 1 || cfg.WorkerConcurrency > 64 {
		fail("HEARTH_WORKER_CONCURRENCY must be between 1 and 64, got %d", cfg.WorkerConcurrency)
	}
	if d, err := time.ParseDuration(envOr("HEARTH_WORKER_LEASE", "5m")); err != nil {
		fail("HEARTH_WORKER_LEASE is not a valid duration: %w", err)
	} else if d < 30*time.Second {
		// Shorter than the slowest legitimate job and a healthy worker gets its
		// job taken out from under it while it is still running, which turns
		// one slow reindex into two and then four.
		fail("HEARTH_WORKER_LEASE must be at least 30s, got %s", d)
	} else {
		cfg.WorkerLease = d
	}

	cfg.OpenSearchURL = strings.TrimSpace(os.Getenv("HEARTH_OPENSEARCH_URL"))
	cfg.OpenSearchIndex = envOr("HEARTH_OPENSEARCH_INDEX", "hearth")
	cfg.OpenSearchUsername = os.Getenv("HEARTH_OPENSEARCH_USERNAME")
	cfg.OpenSearchPassword = os.Getenv("HEARTH_OPENSEARCH_PASSWORD")
	if cfg.OpenSearchURL != "" && !strings.HasPrefix(cfg.OpenSearchURL, "http://") &&
		!strings.HasPrefix(cfg.OpenSearchURL, "https://") {
		// Unlike the object store endpoint, this one IS a URL. The two
		// conventions differ because their clients do, and mixing them up
		// produces a client that signs requests for a host that does not exist.
		fail("HEARTH_OPENSEARCH_URL must include a scheme, got %q", cfg.OpenSearchURL)
	}

	// The shared secret the estate's MTA presents on the inbound endpoint.
	// Empty disables inbound mail, which is the right default: a path that
	// files anything it is sent as a work order is not a path to leave open,
	// and a deployment that wants it will say so.
	cfg.InboundKey = strings.TrimSpace(os.Getenv("HEARTH_INBOUND_KEY"))
	cfg.EncryptionKey = strings.TrimSpace(os.Getenv("HEARTH_ENCRYPTION_KEY"))
	cfg.VAPIDKeyFile = strings.TrimSpace(os.Getenv("HEARTH_VAPID_KEY_FILE"))
	cfg.PushSubject = strings.TrimSpace(os.Getenv("HEARTH_PUSH_SUBJECT"))
	cfg.Version = strings.TrimSpace(os.Getenv("HEARTH_VERSION"))
	cfg.GoogleClientID = strings.TrimSpace(os.Getenv("HEARTH_GOOGLE_CLIENT_ID"))
	cfg.GoogleClientSecret = os.Getenv("HEARTH_GOOGLE_CLIENT_SECRET")

	// The deployment-wide safety catch on agents. On means every agent write
	// becomes a suggestion regardless of what its token was given, for a site
	// that wants agents reading and proposing and nothing else. Defaults to
	// off, because a token that says write and does not is worse than either.
	cfg.AgentsSuggestOnly = envBool("HEARTH_AGENTS_SUGGEST_ONLY", false)

	cfg.SMTPHost = strings.TrimSpace(os.Getenv("HEARTH_SMTP_HOST"))
	cfg.SMTPFrom = strings.TrimSpace(os.Getenv("HEARTH_SMTP_FROM"))
	cfg.SMTPUsername = os.Getenv("HEARTH_SMTP_USERNAME")
	cfg.SMTPPassword = os.Getenv("HEARTH_SMTP_PASSWORD")
	cfg.SMTPStartTLS = envBool("HEARTH_SMTP_STARTTLS", true)
	if cfg.SMTPHost != "" {
		if !strings.Contains(cfg.SMTPHost, ":") {
			// A relay on the wrong port fails at send time, hours later, in a
			// job nobody is watching. Say it now.
			fail("HEARTH_SMTP_HOST must be host:port, got %q", cfg.SMTPHost)
		}
		if cfg.SMTPFrom == "" {
			fail("HEARTH_SMTP_FROM is required when HEARTH_SMTP_HOST is set")
		}
	}

	cfg.OIDCIssuer = strings.TrimSpace(os.Getenv("HEARTH_OIDC_ISSUER"))
	cfg.OIDCClientID = strings.TrimSpace(os.Getenv("HEARTH_OIDC_CLIENT_ID"))
	cfg.OIDCClientSecret = os.Getenv("HEARTH_OIDC_CLIENT_SECRET")
	cfg.OIDCScopes = splitList(os.Getenv("HEARTH_OIDC_SCOPES"))
	cfg.OIDCAllowedDomains = splitList(os.Getenv("HEARTH_OIDC_ALLOWED_DOMAINS"))
	cfg.OIDCRequiredRoles = splitList(os.Getenv("HEARTH_OIDC_REQUIRED_ROLES"))
	cfg.OIDCRequiredOrg = strings.TrimSpace(os.Getenv("HEARTH_OIDC_REQUIRED_ORG"))
	cfg.BootstrapOrg = strings.TrimSpace(os.Getenv("HEARTH_BOOTSTRAP_ORG"))
	cfg.BootstrapOwnerEmail = strings.ToLower(strings.TrimSpace(os.Getenv("HEARTH_BOOTSTRAP_OWNER_EMAIL")))
	cfg.BootstrapOwnerName = strings.TrimSpace(os.Getenv("HEARTH_BOOTSTRAP_OWNER_NAME"))
	cfg.OIDCGuestRoles = splitList(os.Getenv("HEARTH_OIDC_GUEST_ROLES"))
	cfg.OIDCGuestDomains = splitList(os.Getenv("HEARTH_OIDC_GUEST_DOMAINS"))
	cfg.OIDCProvider = strings.ToLower(strings.TrimSpace(os.Getenv("HEARTH_OIDC_PROVIDER")))
	cfg.AssertionPublicKey = strings.TrimSpace(os.Getenv("HEARTH_ASSERTION_PUBLIC_KEY"))
	cfg.AssertionAudience = strings.TrimSpace(os.Getenv("HEARTH_ASSERTION_AUDIENCE"))
	if (cfg.AssertionPublicKey == "") != (cfg.AssertionAudience == "") {
		fail("HEARTH_ASSERTION_PUBLIC_KEY and HEARTH_ASSERTION_AUDIENCE go together: set both or neither")
	}
	cfg.MicrosoftTenant = strings.TrimSpace(os.Getenv("HEARTH_MICROSOFT_TENANT"))
	cfg.MicrosoftAllowedTenants = splitList(os.Getenv("HEARTH_MICROSOFT_ALLOWED_TENANTS"))
	cfg.GoogleHostedDomain = strings.ToLower(strings.TrimSpace(os.Getenv("HEARTH_GOOGLE_HOSTED_DOMAIN")))
	cfg.MicrosoftClientID = strings.TrimSpace(os.Getenv("HEARTH_MICROSOFT_CLIENT_ID"))
	cfg.MicrosoftClientSecret = os.Getenv("HEARTH_MICROSOFT_CLIENT_SECRET")
	if v := strings.TrimSpace(os.Getenv("HEARTH_CONNECTORS_INTERVAL")); v != "" {
		d, err := time.ParseDuration(v)
		if err != nil || d < time.Minute {
			fail("HEARTH_CONNECTORS_INTERVAL must be a duration of at least a minute, like 10m, got %q", v)
		}
		cfg.ConnectorsEvery = d
	}
	cfg.MarketingURL = strings.TrimSpace(os.Getenv("HEARTH_MARKETING_URL"))
	cfg.MarketingClientID = strings.TrimSpace(os.Getenv("HEARTH_MARKETING_CLIENT_ID"))
	cfg.MarketingClientSecret = os.Getenv("HEARTH_MARKETING_CLIENT_SECRET")
	cfg.FormsURL = strings.TrimSpace(os.Getenv("HEARTH_FORMS_URL"))
	cfg.FormsAPIKey = os.Getenv("HEARTH_FORMS_API_KEY")
	cfg.SocialURL = strings.TrimSpace(os.Getenv("HEARTH_SOCIAL_URL"))
	cfg.SocialAPIKey = os.Getenv("HEARTH_SOCIAL_API_KEY")
	cfg.ToolsJSON = os.Getenv("HEARTH_TOOLS")
	cfg.PhoneURL = strings.TrimSpace(os.Getenv("HEARTH_PHONE_URL"))
	for _, a := range []struct{ name, url, cred string }{
		{"MARKETING", cfg.MarketingURL, cfg.MarketingClientID + cfg.MarketingClientSecret},
		{"FORMS", cfg.FormsURL, cfg.FormsAPIKey}, {"SOCIAL", cfg.SocialURL, cfg.SocialAPIKey},
	} {
		if a.url != "" && !strings.HasPrefix(a.url, "http://") && !strings.HasPrefix(a.url, "https://") {
			fail("HEARTH_%s_URL must start with http:// or https://, got %q", a.name, a.url)
		}
		if (a.url == "") != (a.cred == "") {
			fail("HEARTH_%s_URL and its credentials must be set together, or neither", a.name)
		}
	}
	cfg.OIDCRoleMap = map[string]string{}
	for _, pair := range splitList(os.Getenv("HEARTH_OIDC_ROLE_MAP")) {
		k, v, ok := strings.Cut(pair, "=")
		if k, v = strings.TrimSpace(k), strings.TrimSpace(v); !ok || k == "" || v == "" {
			fail("HEARTH_OIDC_ROLE_MAP entries are claim=capability, got %q", pair)
			continue
		}
		cfg.OIDCRoleMap[k] = v
	}
	switch cfg.OIDCProvider {
	case "":
	case "microsoft", "google":
		// One app registration serves the sign-in and the connectors, so a sign-in with no client of its own uses it.
		id, secret := cfg.MicrosoftClientID, cfg.MicrosoftClientSecret
		if cfg.OIDCProvider == "google" {
			id, secret = cfg.GoogleClientID, cfg.GoogleClientSecret
		}
		if cfg.OIDCClientID == "" && cfg.OIDCClientSecret == "" {
			cfg.OIDCClientID, cfg.OIDCClientSecret = id, secret
		}
		if cfg.OIDCProvider == "microsoft" && cfg.MicrosoftTenant == "" {
			fail("HEARTH_OIDC_PROVIDER=microsoft needs HEARTH_MICROSOFT_TENANT, a directory id or \"organizations\"")
		}
		if cfg.OIDCProvider == "google" && cfg.GoogleHostedDomain == "" {
			fail("HEARTH_OIDC_PROVIDER=google needs HEARTH_GOOGLE_HOSTED_DOMAIN, the Workspace domain people sign in from")
		}
	default:
		fail("HEARTH_OIDC_PROVIDER must be microsoft or google, got %q", cfg.OIDCProvider)
	}
	if cfg.OIDCProvider != "" && (cfg.OIDCClientID == "" || cfg.OIDCClientSecret == "") {
		fail("HEARTH_OIDC_PROVIDER=%s needs a client id and secret: HEARTH_%s_CLIENT_ID and HEARTH_%s_CLIENT_SECRET, or HEARTH_OIDC_CLIENT_ID and HEARTH_OIDC_CLIENT_SECRET",
			cfg.OIDCProvider, strings.ToUpper(cfg.OIDCProvider), strings.ToUpper(cfg.OIDCProvider))
	}
	cfg.OIDCName = strings.TrimSpace(os.Getenv("HEARTH_OIDC_NAME"))
	cfg.LocalLoginForm = envBool("HEARTH_LOCAL_LOGIN_FORM", true)

	// All three together, or none. A PARTIAL configuration is rejected rather
	// than half-applied: a half-configured provider fails at login time rather
	// than at startup, and "SSO is set up and every login fails" is a far worse
	// place to discover a typo than "SSO is not set up".
	set, need := 0, 3
	for _, v := range []string{cfg.OIDCIssuer, cfg.OIDCClientID, cfg.OIDCClientSecret} {
		if v != "" {
			set++
		}
	}
	if cfg.OIDCProvider != "" {
		// A preset derives the issuer, so the client id and secret are the two that have to come together.
		need = 2
		if cfg.OIDCIssuer != "" {
			set--
		}
	}
	if set > 0 && set < need {
		fail("HEARTH_OIDC_ISSUER, HEARTH_OIDC_CLIENT_ID and HEARTH_OIDC_CLIENT_SECRET " +
			"must all be set together, or none of them")
	}
	if !cfg.LocalLoginForm && !cfg.SSOEnabled() {
		// A door with no form and no button is a locked door.
		fail("HEARTH_LOCAL_LOGIN_FORM=false needs single sign-on (HEARTH_OIDC_*): the sign-in page would have nothing on it")
	}
	if cfg.OIDCRequiredOrg != "" && !cfg.SSOEnabled() {
		fail("HEARTH_OIDC_REQUIRED_ORG needs single sign-on (HEARTH_OIDC_*): there is no sign-in to check it on")
	}
	if cfg.BootstrapOwnerEmail != "" || cfg.BootstrapOrg != "" {
		if cfg.BootstrapOrg == "" || !strings.Contains(cfg.BootstrapOwnerEmail, "@") {
			fail("HEARTH_BOOTSTRAP_ORG and HEARTH_BOOTSTRAP_OWNER_EMAIL (an address) must be set together, or neither")
		}
	}
	cfg.TrustedProxies = splitList(os.Getenv("HEARTH_TRUSTED_PROXIES"))
	cfg.MCPAudience = strings.TrimSpace(os.Getenv("HEARTH_MCP_AUDIENCE"))
	cfg.MCPRequiredRole = strings.TrimSpace(os.Getenv("HEARTH_MCP_REQUIRED_ROLE"))
	cfg.HalyardAudience = strings.TrimSpace(os.Getenv("HEARTH_HALYARD_AUDIENCE"))
	if cfg.HalyardAudience == "" && cfg.OIDCIssuer != "" {
		cfg.HalyardAudience = "hearth-halyard"
	}
	cfg.AssistantBaseURL = strings.TrimRight(strings.TrimSpace(os.Getenv("HEARTH_ASSISTANT_BASE_URL")), "/")
	cfg.AssistantModel = strings.TrimSpace(os.Getenv("HEARTH_ASSISTANT_MODEL"))
	cfg.LiveKitURL = strings.TrimRight(strings.TrimSpace(os.Getenv("HEARTH_LIVEKIT_URL")), "/")
	cfg.LiveKitAPIURL = strings.TrimRight(strings.TrimSpace(os.Getenv("HEARTH_LIVEKIT_API_URL")), "/")
	cfg.LiveKitAPIKey = strings.TrimSpace(os.Getenv("HEARTH_LIVEKIT_API_KEY"))
	cfg.LiveKitAPISecret = strings.TrimSpace(os.Getenv("HEARTH_LIVEKIT_API_SECRET"))
	cfg.LiveKitDialIn = strings.TrimSpace(os.Getenv("HEARTH_LIVEKIT_DIALIN"))
	if cfg.LiveKitAPISecret != "" && (cfg.LiveKitURL == "" || cfg.LiveKitAPIURL == "" || cfg.LiveKitAPIKey == "" || len(cfg.LiveKitAPISecret) < 32) {
		fail("HEARTH_LIVEKIT_API_SECRET (32 characters or more) needs HEARTH_LIVEKIT_URL, HEARTH_LIVEKIT_API_URL and HEARTH_LIVEKIT_API_KEY")
	}
	cfg.MoxIMAPHost = strings.TrimSpace(os.Getenv("HEARTH_MOX_IMAP_HOST"))
	cfg.MoxSMTPHost = strings.TrimSpace(os.Getenv("HEARTH_MOX_SMTP_HOST"))
	cfg.MoxAdminURL = strings.TrimRight(strings.TrimSpace(os.Getenv("HEARTH_MOX_ADMIN_URL")), "/")
	cfg.MoxAdminPassword = strings.TrimSpace(os.Getenv("HEARTH_MOX_ADMIN_PASSWORD"))
	cfg.MoxDomain = strings.TrimSpace(os.Getenv("HEARTH_MOX_DOMAIN"))
	cfg.MailForwards = strings.TrimSpace(os.Getenv("HEARTH_MAIL_FORWARDS"))
	cfg.AssistantImageModel = strings.TrimSpace(os.Getenv("HEARTH_ASSISTANT_IMAGE_MODEL"))
	cfg.AssistantSpeechModel = strings.TrimSpace(os.Getenv("HEARTH_ASSISTANT_SPEECH_MODEL"))
	cfg.AssistantTranscribeModel = strings.TrimSpace(os.Getenv("HEARTH_ASSISTANT_TRANSCRIBE_MODEL"))
	cfg.AssistantTranscribeURL = strings.TrimSpace(os.Getenv("HEARTH_ASSISTANT_TRANSCRIBE_URL"))
	if cfg.AssistantTranscribeURL != "" {
		if u, err := url.Parse(cfg.AssistantTranscribeURL); err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			fail("HEARTH_ASSISTANT_TRANSCRIBE_URL must be an http or https address, got %q", cfg.AssistantTranscribeURL)
		}
	}
	cfg.AssistantMediaBaseURL = strings.TrimRight(strings.TrimSpace(os.Getenv("HEARTH_ASSISTANT_MEDIA_BASE_URL")), "/")
	if cfg.AssistantMediaBaseURL != "" {
		if u, err := url.Parse(cfg.AssistantMediaBaseURL); err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			fail("HEARTH_ASSISTANT_MEDIA_BASE_URL must be an http or https address, got %q", cfg.AssistantMediaBaseURL)
		}
	}
	cfg.AssistantAPIKey = strings.TrimSpace(os.Getenv("HEARTH_ASSISTANT_API_KEY"))
	// The Notebook's embedding model. nomic-embed-text is what the private model app carries for it.
	cfg.AssistantEmbedModel = strings.TrimSpace(os.Getenv("HEARTH_ASSISTANT_EMBED_MODEL"))
	if cfg.AssistantEmbedModel == "" {
		cfg.AssistantEmbedModel = "nomic-embed-text"
	}
	if cfg.AssistantBaseURL != "" {
		if u, err := url.Parse(cfg.AssistantBaseURL); err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			fail("HEARTH_ASSISTANT_BASE_URL must be an http or https address, got %q", cfg.AssistantBaseURL)
		}
		if cfg.AssistantModel == "" {
			fail("HEARTH_ASSISTANT_BASE_URL is set but HEARTH_ASSISTANT_MODEL is not: name the model the server runs")
		}
	}
	cfg.HubJWKSURL = strings.TrimSpace(os.Getenv("HEARTH_HUB_JWKS_URL"))
	cfg.HubAudience = strings.TrimSpace(os.Getenv("HEARTH_HUB_AUDIENCE"))
	cfg.HubCAFile = strings.TrimSpace(os.Getenv("HEARTH_HUB_CA_FILE"))
	if cfg.HubJWKSURL != "" {
		if u, err := url.Parse(cfg.HubJWKSURL); err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			fail("HEARTH_HUB_JWKS_URL must be an absolute http or https URL, got %q", cfg.HubJWKSURL)
		}
		if cfg.HubAudience == "" {
			cfg.HubAudience = "hearth"
		}
		if cfg.OIDCIssuer == "" {
			fail("HEARTH_HUB_JWKS_URL needs HEARTH_OIDC_ISSUER: the Hub's subjects are looked up under that issuer")
		}
	}
	cfg.MCPPublicURL = cfg.PublicBaseURL
	if v := strings.TrimSpace(os.Getenv("HEARTH_MCP_PUBLIC_URL")); v != "" {
		u, err := url.Parse(strings.TrimSuffix(v, "/"))
		if err != nil || !u.IsAbs() {
			fail("HEARTH_MCP_PUBLIC_URL must be an absolute URL, got %q", v)
		} else {
			cfg.MCPPublicURL = u
		}
	}
	if cfg.MCPAudience != "" && cfg.OIDCIssuer == "" {
		fail("HEARTH_MCP_AUDIENCE needs HEARTH_OIDC_ISSUER: tokens are checked against that issuer")
	}
	if cfg.MCPAudience != "" && cfg.MCPAudience == cfg.OIDCClientID {
		// The browser login's client is not a resource. A token minted for the
		// login page must not double as a key to the connector endpoint.
		fail("HEARTH_MCP_AUDIENCE must not be the browser login's client id (%q)", cfg.OIDCClientID)
	}
	if cfg.MCPRequiredRole != "" && cfg.MCPAudience == "" {
		fail("HEARTH_MCP_REQUIRED_ROLE is set but HEARTH_MCP_AUDIENCE is not, so nobody can sign in to check it")
	}

	if cfg.OIDCIssuer != "" && !strings.HasPrefix(cfg.OIDCIssuer, "https://") &&
		cfg.Env == "production" {
		fail("HEARTH_OIDC_ISSUER must be https in production, got %q", cfg.OIDCIssuer)
	}

	loadBackend(cfg, fail)
	loadUniversity(cfg, fail)
	loadVordSync(cfg, fail)

	d, err := time.ParseDuration(envOr("HEARTH_SHUTDOWN_TIMEOUT", "20s"))
	if err != nil {
		fail("HEARTH_SHUTDOWN_TIMEOUT is not a valid duration: %w", err)
	} else if d <= 0 {
		fail("HEARTH_SHUTDOWN_TIMEOUT must be positive, got %s", d)
	} else {
		cfg.ShutdownTimeout = d
	}

	if len(errs) > 0 {
		return nil, errors.Join(errs...)
	}
	return cfg, nil
}

// loadBackend reads and checks the storage back end settings. An invalid
// combination fails here, at startup, rather than on the first request that
// reaches for a store that was never configured.
func loadBackend(cfg *Config, fail func(string, ...any)) {
	cfg.Backend = strings.ToLower(strings.TrimSpace(envOr("HEARTH_BACKEND", BackendPostgres)))
	raw := strings.TrimSpace(os.Getenv("HEARTH_EMBEROPS_URL"))
	cfg.EmberOPSAudience = envOr("HEARTH_EMBEROPS_AUDIENCE", "emberops")
	cfg.ThothURL = strings.TrimRight(strings.TrimSpace(os.Getenv("HEARTH_THOTH_URL")), "/")
	cfg.ThothAudience = envOr("HEARTH_THOTH_AUDIENCE", "thoth-api")
	cfg.EmberOPSClientID = strings.TrimSpace(os.Getenv("HEARTH_EMBEROPS_CLIENT_ID"))
	cfg.EmberOPSClientSecret = os.Getenv("HEARTH_EMBEROPS_CLIENT_SECRET")

	switch cfg.Backend {
	case BackendPostgres:
		// Settings for a back end that is not selected are a mistake worth
		// stopping on: someone believes the switch is made and it is not.
		for k, v := range map[string]string{
			"HEARTH_EMBEROPS_URL":           raw,
			"HEARTH_EMBEROPS_CLIENT_ID":     cfg.EmberOPSClientID,
			"HEARTH_EMBEROPS_CLIENT_SECRET": cfg.EmberOPSClientSecret,
		} {
			if v != "" {
				fail("%s is set but HEARTH_BACKEND is %q; set HEARTH_BACKEND=emberops or unset it", k, BackendPostgres)
			}
		}
		return
	case BackendEmberOPS:
	default:
		fail("HEARTH_BACKEND must be %s or %s, got %q", BackendPostgres, BackendEmberOPS, cfg.Backend)
		return
	}

	if raw == "" {
		fail("HEARTH_EMBEROPS_URL is required when HEARTH_BACKEND=emberops (e.g. https://ops.example.com)")
	} else if u, err := url.Parse(strings.TrimSuffix(raw, "/")); err != nil || !u.IsAbs() || u.Host == "" {
		fail("HEARTH_EMBEROPS_URL must be an absolute URL, got %q", raw)
	} else if u.Scheme != "https" && u.Scheme != "http" {
		fail("HEARTH_EMBEROPS_URL must be http or https, got %q", raw)
	} else if u.Scheme != "https" && cfg.Env == "production" {
		fail("HEARTH_EMBEROPS_URL must be https in production, got %q", raw)
	} else {
		cfg.EmberOPSURL = u
	}

	if in := strings.TrimSpace(os.Getenv("HEARTH_EMBEROPS_INTERNAL_URL")); in != "" {
		if u, err := url.Parse(strings.TrimSuffix(in, "/")); err != nil || !u.IsAbs() || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") {
			fail("HEARTH_EMBEROPS_INTERNAL_URL must be an absolute http or https URL, got %q", in)
		} else {
			cfg.EmberOPSInternalURL = u
		}
	}

	if cfg.EmberOPSClientID == "" || cfg.EmberOPSClientSecret == "" {
		fail("HEARTH_EMBEROPS_CLIENT_ID and HEARTH_EMBEROPS_CLIENT_SECRET are required when " +
			"HEARTH_BACKEND=emberops: importers, rules and scheduled work have no signed-in person")
	}
	// The person's own Vord token is what EmberOPS authorises, so there must be
	// a Vord sign-in to take it from, and a key to keep it sealed at rest.
	if cfg.OIDCIssuer == "" || cfg.OIDCClientID == "" || cfg.OIDCClientSecret == "" {
		fail("HEARTH_BACKEND=emberops needs single sign-on (HEARTH_OIDC_*): EmberOps is called with the signed-in person's Vord token")
	}
	if cfg.EncryptionKey == "" {
		fail("HEARTH_ENCRYPTION_KEY is required when HEARTH_BACKEND=emberops: access and refresh tokens are kept sealed in the session")
	}
	if cfg.EmberOPSAudience == cfg.OIDCClientID {
		fail("HEARTH_EMBEROPS_AUDIENCE must not be the browser login's client id (%q)", cfg.OIDCClientID)
	}

	tzName := envOr("HEARTH_EMBEROPS_TIMEZONE", "UTC")
	if loc, err := time.LoadLocation(tzName); err != nil {
		fail("HEARTH_EMBEROPS_TIMEZONE is not a time zone: %q", tzName)
	} else {
		cfg.EmberOPSTimezone = loc
	}

	cfg.EmberOPSCurrencyPerCent = 0.01
	cfg.EmberOPSCRMParties = envOr("HEARTH_EMBEROPS_CRM_PARTIES", "postgres")
	if cfg.EmberOPSCRMParties != "postgres" && cfg.EmberOPSCRMParties != "emberops" {
		fail("HEARTH_EMBEROPS_CRM_PARTIES must be postgres or emberops, got %q", cfg.EmberOPSCRMParties)
	}
	if raw := strings.TrimSpace(os.Getenv("HEARTH_EMBEROPS_CURRENCY_PER_CENT")); raw != "" {
		v, err := strconv.ParseFloat(raw, 64)
		if err != nil || v <= 0 || v > 10 {
			fail("HEARTH_EMBEROPS_CURRENCY_PER_CENT must be a number above 0 and at most 10 (0.01 for dollars), got %q", raw)
		} else {
			cfg.EmberOPSCurrencyPerCent = v
		}
	}

	ttl, err := time.ParseDuration(envOr("HEARTH_EMBEROPS_CACHE_TTL", "5s"))
	switch {
	case err != nil:
		fail("HEARTH_EMBEROPS_CACHE_TTL is not a valid duration: %w", err)
	case ttl < 0 || ttl > time.Minute:
		fail("HEARTH_EMBEROPS_CACHE_TTL must be between 0 and 1m, got %s", ttl)
	default:
		cfg.EmberOPSCacheTTL = ttl
	}
}

// MailEnabled reports whether there is anywhere to send.
func (c *Config) MailEnabled() bool { return c.SMTPHost != "" && c.SMTPFrom != "" }

// SearchClusterEnabled reports whether an external search engine is configured.
func (c *Config) SearchClusterEnabled() bool { return c.OpenSearchURL != "" }

// SSOEnabled reports whether single sign-on is configured.
func (c *Config) SSOEnabled() bool {
	return (c.OIDCIssuer != "" || c.OIDCProvider != "") && c.OIDCClientID != "" && c.OIDCClientSecret != ""
}

// loadUniversity reads the University's settings. It is on when HEARTH_UNIVERSITY_URL is set, whichever storage back end is in use.
func loadUniversity(cfg *Config, fail func(string, ...any)) {
	raw := strings.TrimSpace(os.Getenv("HEARTH_UNIVERSITY_URL"))
	cfg.UniversityClientID = strings.TrimSpace(os.Getenv("HEARTH_UNIVERSITY_CLIENT_ID"))
	cfg.UniversityClientSecret = os.Getenv("HEARTH_UNIVERSITY_CLIENT_SECRET")
	cfg.UniversityWebhookSecret = os.Getenv("HEARTH_UNIVERSITY_WEBHOOK_SECRET")
	cfg.UniversityAssigners = splitList(os.Getenv("HEARTH_UNIVERSITY_ASSIGNERS"))
	cfg.UniversityPoll = 5 * time.Minute
	if v := strings.TrimSpace(os.Getenv("HEARTH_UNIVERSITY_POLL")); v != "" {
		d, err := time.ParseDuration(v)
		if err != nil || d < 10*time.Second {
			fail("HEARTH_UNIVERSITY_POLL must be a duration of at least 10s, got %q", v)
		} else {
			cfg.UniversityPoll = d
		}
	}
	cfg.UniversityTokenURL = strings.TrimSpace(os.Getenv("HEARTH_UNIVERSITY_TOKEN_URL"))
	cfg.UniversityPublicURL = strings.TrimRight(strings.TrimSpace(os.Getenv("HEARTH_UNIVERSITY_PUBLIC_URL")), "/")
	// Computed after the University address is read: the origins that may frame the chat and call the search include it.
	cfg.EmbedOrigins = embedOrigins(cfg)
	if raw == "" {
		if cfg.UniversityClientID != "" || cfg.UniversityClientSecret != "" {
			fail("HEARTH_UNIVERSITY_URL is required when HEARTH_UNIVERSITY_CLIENT_ID or HEARTH_UNIVERSITY_CLIENT_SECRET is set")
		}
		return
	}
	u, err := url.Parse(raw)
	if err != nil || !u.IsAbs() || u.Host == "" {
		fail("HEARTH_UNIVERSITY_URL must be an absolute URL, got %q", raw)
		return
	}
	cfg.UniversityURL = u
	if !cfg.EmberOPSBackend() && (cfg.UniversityClientID == "" || cfg.UniversityClientSecret == "") {
		fail("HEARTH_UNIVERSITY_CLIENT_ID and HEARTH_UNIVERSITY_CLIENT_SECRET are required with HEARTH_UNIVERSITY_URL")
	}
}

// loadVordSync reads the Executive role sync's settings. On when HEARTH_VORD_SYNC_URL is set, and then the client is required.
func loadVordSync(cfg *Config, fail func(string, ...any)) {
	cfg.VordSyncURL = strings.TrimRight(strings.TrimSpace(os.Getenv("HEARTH_VORD_SYNC_URL")), "/")
	cfg.VordSyncClientID = strings.TrimSpace(os.Getenv("HEARTH_VORD_SYNC_CLIENT_ID"))
	cfg.VordSyncClientSecret = os.Getenv("HEARTH_VORD_SYNC_CLIENT_SECRET")
	cfg.VordSyncRealm = envOr("HEARTH_VORD_SYNC_REALM", "fireball")
	cfg.VordSyncRole = envOr("HEARTH_VORD_SYNC_ROLE", "fireball-executive")
	cfg.VordSyncKeep = splitList(os.Getenv("HEARTH_VORD_SYNC_KEEP"))
	if cfg.VordSyncURL == "" {
		if cfg.VordSyncClientID != "" || cfg.VordSyncClientSecret != "" {
			fail("HEARTH_VORD_SYNC_URL is required when HEARTH_VORD_SYNC_CLIENT_ID or HEARTH_VORD_SYNC_CLIENT_SECRET is set")
		}
		return
	}
	if cfg.VordSyncClientID == "" || cfg.VordSyncClientSecret == "" {
		fail("HEARTH_VORD_SYNC_CLIENT_ID and HEARTH_VORD_SYNC_CLIENT_SECRET are required with HEARTH_VORD_SYNC_URL")
	}
}

// splitList parses a comma separated setting, ignoring blanks and spacing.
func splitList(v string) []string {
	if strings.TrimSpace(v) == "" {
		return nil
	}
	parts := strings.Split(v, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// IsProduction reports whether guardrails that only matter on a real hostname
// should be active.
func (c *Config) IsProduction() bool { return c.Env == "production" }

func envOr(key, fallback string) string {
	if v, ok := os.LookupEnv(key); ok && v != "" {
		return v
	}
	return fallback
}

// envInt parses a whole-number setting. An unparseable value falls back to the
// default and is then range checked by the caller, so a typo produces a working
// deployment with a sane value rather than a pod that will not start.
func envInt(key string, fallback int) int {
	v, ok := os.LookupEnv(key)
	if !ok || v == "" {
		return fallback
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return fallback
	}
	return n
}

// envBool parses a boolean setting, falling back rather than failing, because
// none of its callers are security relevant.
func envBool(key string, fallback bool) bool {
	v, ok := os.LookupEnv(key)
	if !ok || v == "" {
		return fallback
	}
	b, err := strconv.ParseBool(v)
	if err != nil {
		return fallback
	}
	return b
}

// Blob is this configuration as the object store package wants it.
func (c Config) Blob() blob.Config {
	return blob.Config{
		Backend:            c.StorageBackend,
		Bucket:             c.S3Bucket,
		Endpoint:           c.S3Endpoint,
		PublicEndpoint:     c.S3PublicEndpoint,
		AccessKey:          c.S3AccessKey,
		SecretKey:          c.S3SecretKey,
		Region:             c.S3Region,
		UseSSL:             c.S3UseSSL,
		PublicUseSSL:       c.S3PublicUseSSL,
		PathStyle:          c.S3PathStyle,
		AzureAccount:       c.AzureAccount,
		AzureKey:           c.AzureKey,
		AzureEndpoint:      c.AzureEndpoint,
		GCSCredentialsJSON: c.GCSCredentialsJSON,
		GCSEndpoint:        c.GCSEndpoint,
	}
}

// loadStorage reads the object store settings under one prefix. The server and
// hearthctl read them under HEARTH_; the migration tool reads a second set under
// HEARTH_SRC_, for the store it is copying out of.
func loadStorage(p string, cfg *Config, fail func(string, ...any)) {
	cfg.StorageBackend = strings.ToLower(strings.TrimSpace(envOr(p+"STORAGE_BACKEND", "garage")))
	cfg.S3Endpoint = os.Getenv(p + "S3_ENDPOINT")
	cfg.S3PublicEndpoint = os.Getenv(p + "S3_PUBLIC_ENDPOINT")
	cfg.S3AccessKey = os.Getenv(p + "S3_ACCESS_KEY")
	cfg.S3SecretKey = os.Getenv(p + "S3_SECRET_KEY")
	// HEARTH_STORAGE_BUCKET names the bucket (the container, on Azure) for every
	// backend. HEARTH_S3_BUCKET is the older name for it and still works.
	cfg.S3Bucket = envOr(p+"STORAGE_BUCKET", envOr(p+"S3_BUCKET", "hearth"))
	cfg.S3Region = os.Getenv(p + "S3_REGION")
	cfg.S3UseSSL = envBool(p+"S3_USE_SSL", false)
	cfg.S3PathStyle = envBool(p+"S3_PATH_STYLE", false)
	cfg.S3PublicUseSSL = envBool(p+"S3_PUBLIC_USE_SSL", true)
	cfg.AzureAccount = os.Getenv(p + "AZURE_ACCOUNT")
	cfg.AzureKey = os.Getenv(p + "AZURE_KEY")
	cfg.AzureEndpoint = os.Getenv(p + "AZURE_ENDPOINT")
	cfg.GCSCredentialsJSON = os.Getenv(p + "GCS_CREDENTIALS_JSON")
	cfg.GCSEndpoint = os.Getenv(p + "GCS_ENDPOINT")
	if f := os.Getenv(p + "GCS_CREDENTIALS_FILE"); f != "" && cfg.GCSCredentialsJSON == "" {
		b, err := os.ReadFile(f)
		if err != nil {
			fail(p+"GCS_CREDENTIALS_FILE: %w", err)
		} else {
			cfg.GCSCredentialsJSON = string(b)
		}
	}

	var storageRequired map[string]string
	switch cfg.StorageBackend {
	case "garage", "s3":
		storageRequired = map[string]string{
			p + "S3_ENDPOINT":        cfg.S3Endpoint,
			p + "S3_PUBLIC_ENDPOINT": cfg.S3PublicEndpoint,
			p + "S3_ACCESS_KEY":      cfg.S3AccessKey,
			p + "S3_SECRET_KEY":      cfg.S3SecretKey,
		}
	case "azure":
		storageRequired = map[string]string{
			p + "AZURE_ACCOUNT": cfg.AzureAccount,
			p + "AZURE_KEY":     cfg.AzureKey,
		}
	case "gcs":
		// Application default credentials are allowed, so nothing is required
		// beyond the bucket, which has a default.
	default:
		fail(p+"STORAGE_BACKEND must be garage, s3, azure or gcs, got %q", cfg.StorageBackend)
	}
	for name, v := range storageRequired {
		if v == "" {
			fail("%s is required", name)
		}
	}

	// An endpoint carrying a scheme is the commonest mistake here, and the SDK
	// treats it as part of the hostname, producing a signature for a host that
	// does not exist.
	if cfg.StorageBackend == "garage" || cfg.StorageBackend == "s3" {
		for name, v := range map[string]string{
			p + "S3_ENDPOINT":        cfg.S3Endpoint,
			p + "S3_PUBLIC_ENDPOINT": cfg.S3PublicEndpoint,
		} {
			if strings.Contains(v, "://") {
				fail("%s must be host:port with no scheme, got %q", name, v)
			}
		}
	}

}

// LoadStorage reads only the object store settings under a prefix (HEARTH_, or
// HEARTH_SRC_ for a migration's source) and returns them, or every error found.
// It needs no database and no public base URL.
func LoadStorage(prefix string) (blob.Config, error) {
	var errs []error
	fail := func(format string, args ...any) { errs = append(errs, fmt.Errorf(format, args...)) }
	cfg := &Config{}
	loadStorage(prefix, cfg, fail)
	if len(errs) > 0 {
		return blob.Config{}, errors.Join(errs...)
	}
	return cfg.Blob(), nil
}

// embedOrigins is the list of sites that may frame the chat: the ones named in HEARTH_EMBED_ORIGINS plus the EmberOps address and
// the University's public address, each reduced to its scheme and host. Anything that is not an absolute http or https address is
// left out, because a frame-ancestors entry that is not an origin would be ignored by the browser or widen the policy.
func embedOrigins(cfg *Config) []string {
	var raw []string
	raw = append(raw, splitList(os.Getenv("HEARTH_EMBED_ORIGINS"))...)
	if cfg.EmberOPSURL != nil {
		raw = append(raw, cfg.EmberOPSURL.String())
	}
	raw = append(raw, cfg.UniversityPublicURL)
	var out []string
	seen := map[string]bool{}
	for _, v := range raw {
		u, err := url.Parse(strings.TrimSpace(v))
		if err != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") {
			continue
		}
		o := u.Scheme + "://" + u.Host
		if !seen[o] {
			seen[o] = true
			out = append(out, o)
		}
	}
	return out
}
