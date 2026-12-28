package config

import (
	"net/url"
	"strings"
	"testing"
)

// validEnv sets everything required, so each test can then invalidate exactly
// the one thing it is about.
func validEnv(t *testing.T) {
	t.Helper()
	t.Setenv("HEARTH_PUBLIC_BASE_URL", "https://hearth.example.com")
	t.Setenv("HEARTH_DATABASE_URL", "postgres://u:p@db:5432/hearth")
	t.Setenv("HEARTH_S3_ENDPOINT", "minio:9000")
	t.Setenv("HEARTH_S3_PUBLIC_ENDPOINT", "files.hearth.example.com")
	t.Setenv("HEARTH_S3_ACCESS_KEY", "key")
	t.Setenv("HEARTH_S3_SECRET_KEY", "secret")
}

func TestLoadRequiresPublicBaseURL(t *testing.T) {
	validEnv(t)
	t.Setenv("HEARTH_PUBLIC_BASE_URL", "")

	_, err := Load()
	if err == nil {
		t.Fatal("expected an error when HEARTH_PUBLIC_BASE_URL is unset")
	}
	if !strings.Contains(err.Error(), "HEARTH_PUBLIC_BASE_URL is required") {
		t.Fatalf("error should name the missing variable, got: %v", err)
	}
}

func TestLoadReportsEveryErrorAtOnce(t *testing.T) {
	// An operator fixing a deployment should get the whole list, not one
	// missing variable per restart.
	validEnv(t)
	t.Setenv("HEARTH_PUBLIC_BASE_URL", "")
	t.Setenv("HEARTH_DATABASE_URL", "")
	t.Setenv("HEARTH_ENV", "banana")
	t.Setenv("HEARTH_LOG_FORMAT", "morse")
	t.Setenv("HEARTH_SHUTDOWN_TIMEOUT", "ages")

	_, err := Load()
	if err == nil {
		t.Fatal("expected errors")
	}
	for _, want := range []string{
		"HEARTH_PUBLIC_BASE_URL",
		"HEARTH_DATABASE_URL",
		"HEARTH_ENV",
		"HEARTH_LOG_FORMAT",
		"HEARTH_SHUTDOWN_TIMEOUT",
	} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("expected the joined error to mention %s, got:\n%v", want, err)
		}
	}
}

func TestLoadRejectsRelativeBaseURL(t *testing.T) {
	validEnv(t)
	t.Setenv("HEARTH_PUBLIC_BASE_URL", "/hearth")

	_, err := Load()
	if err == nil {
		t.Fatal("expected a relative URL to be rejected")
	}
}

func TestLoadRequiresDatabaseURL(t *testing.T) {
	validEnv(t)
	t.Setenv("HEARTH_DATABASE_URL", "")

	_, err := Load()
	if err == nil {
		t.Fatal("expected an error when HEARTH_DATABASE_URL is unset")
	}
	if !strings.Contains(err.Error(), "HEARTH_DATABASE_URL is required") {
		t.Fatalf("error should name the missing variable, got: %v", err)
	}
}

func TestLoadRejectsNonPostgresDatabaseURL(t *testing.T) {
	validEnv(t)
	// The commonest paste mistake is a bare hostname or a JDBC URL. Accepting
	// it silently produces a connection error much later and further away.
	t.Setenv("HEARTH_DATABASE_URL", "jdbc:postgresql://db:5432/hearth")

	if _, err := Load(); err == nil {
		t.Fatal("expected a JDBC-style URL to be rejected")
	}
}

func TestLoadDefaultsAndTrimsTrailingSlash(t *testing.T) {
	validEnv(t)
	t.Setenv("HEARTH_PUBLIC_BASE_URL", "https://hearth.example.com/")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got := cfg.PublicBaseURL.String(); got != "https://hearth.example.com" {
		t.Errorf("trailing slash should be trimmed, got %q", got)
	}
	if cfg.Addr != ":8080" {
		t.Errorf("default Addr = %q, want :8080", cfg.Addr)
	}
	if cfg.Env != "development" {
		t.Errorf("default Env = %q, want development", cfg.Env)
	}
	if cfg.IsProduction() {
		t.Error("development must not report as production")
	}
}

// The guard that prevents the predecessor's dead-download bug from shipping.
func TestProductionRejectsIdenticalS3Endpoints(t *testing.T) {
	validEnv(t)
	t.Setenv("HEARTH_ENV", "production")
	// The mistake: pointing browsers at the in-cluster address. Every presigned
	// URL would then be valid and unreachable, failing with nothing in any log.
	t.Setenv("HEARTH_S3_ENDPOINT", "minio:9000")
	t.Setenv("HEARTH_S3_PUBLIC_ENDPOINT", "minio:9000")

	_, err := Load()
	if err == nil {
		t.Fatal("production accepted a public S3 endpoint identical to the internal one")
	}
	if !strings.Contains(err.Error(), "HEARTH_S3_PUBLIC_ENDPOINT") {
		t.Errorf("error should name the variable, got: %v", err)
	}
}

// Development is allowed to point both at the same place, because there is only
// one address and the browser is on the same host.
func TestDevelopmentAllowsIdenticalS3Endpoints(t *testing.T) {
	validEnv(t)
	t.Setenv("HEARTH_ENV", "development")
	t.Setenv("HEARTH_S3_ENDPOINT", "127.0.0.1:9000")
	t.Setenv("HEARTH_S3_PUBLIC_ENDPOINT", "127.0.0.1:9000")

	if _, err := Load(); err != nil {
		t.Fatalf("development should allow identical endpoints: %v", err)
	}
}

func TestS3EndpointRejectsAScheme(t *testing.T) {
	validEnv(t)
	// The SDK treats a scheme as part of the hostname and signs for a host that
	// does not exist, which fails in a way that looks nothing like the cause.
	t.Setenv("HEARTH_S3_ENDPOINT", "http://minio:9000")

	if _, err := Load(); err == nil {
		t.Fatal("an endpoint with a scheme was accepted")
	}
}

func TestS3CredentialsAreRequired(t *testing.T) {
	validEnv(t)
	t.Setenv("HEARTH_S3_ACCESS_KEY", "")
	t.Setenv("HEARTH_S3_SECRET_KEY", "")

	_, err := Load()
	if err == nil {
		t.Fatal("missing S3 credentials were accepted")
	}
	for _, want := range []string{"HEARTH_S3_ACCESS_KEY", "HEARTH_S3_SECRET_KEY"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error should mention %s, got: %v", want, err)
		}
	}
}

// The region is read as given, and empty means the client's own default
// (us-east-1, MinIO's). Garage only answers requests signed for its region.
func TestS3RegionIsReadAndOptional(t *testing.T) {
	validEnv(t)
	cfg, err := Load()
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if cfg.S3Region != "" {
		t.Errorf("no HEARTH_S3_REGION set, yet the region is %q", cfg.S3Region)
	}

	t.Setenv("HEARTH_S3_REGION", "garage")
	if cfg, err = Load(); err != nil {
		t.Fatalf("load: %v", err)
	}
	if cfg.S3Region != "garage" {
		t.Errorf("HEARTH_S3_REGION=garage read as %q", cfg.S3Region)
	}
}

func emberopsEnv(t *testing.T) {
	t.Helper()
	validEnv(t)
	t.Setenv("HEARTH_BACKEND", "emberops")
	t.Setenv("HEARTH_EMBEROPS_URL", "https://ops.example.com/")
	t.Setenv("HEARTH_EMBEROPS_CLIENT_ID", "hearth-service")
	t.Setenv("HEARTH_EMBEROPS_CLIENT_SECRET", "s3cret")
	t.Setenv("HEARTH_OIDC_ISSUER", "https://vord.example.com/realms/fireball")
	t.Setenv("HEARTH_OIDC_CLIENT_ID", "hearth")
	t.Setenv("HEARTH_OIDC_CLIENT_SECRET", "x")
	t.Setenv("HEARTH_ENCRYPTION_KEY", "MDEyMzQ1Njc4OWFiY2RlZjAxMjM0NTY3ODlhYmNkZWY=")
}

func TestBackendDefaultsToPostgres(t *testing.T) {
	validEnv(t)
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Backend != BackendPostgres || cfg.EmberOPSBackend() {
		t.Fatalf("default backend = %q", cfg.Backend)
	}
}

func TestBackendEmberOPSValid(t *testing.T) {
	emberopsEnv(t)
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.EmberOPSBackend() || cfg.EmberOPSURL.String() != "https://ops.example.com" {
		t.Fatalf("got %q %v", cfg.Backend, cfg.EmberOPSURL)
	}
	if cfg.EmberOPSAudience != "emberops" {
		t.Fatalf("audience = %q", cfg.EmberOPSAudience)
	}
}

func TestBackendRejectsInvalidCombinations(t *testing.T) {
	cases := map[string]struct {
		mutate func(t *testing.T)
		want   string
	}{
		"unknown backend": {func(t *testing.T) { t.Setenv("HEARTH_BACKEND", "mongo") }, "HEARTH_BACKEND must be"},
		"no url":          {func(t *testing.T) { t.Setenv("HEARTH_EMBEROPS_URL", "") }, "HEARTH_EMBEROPS_URL is required"},
		"relative url":    {func(t *testing.T) { t.Setenv("HEARTH_EMBEROPS_URL", "ops.example.com") }, "absolute URL"},
		"http in prod": {func(t *testing.T) {
			t.Setenv("HEARTH_ENV", "production")
			t.Setenv("HEARTH_EMBEROPS_URL", "http://ops.example.com")
		}, "must be https in production"},
		"no client": {func(t *testing.T) { t.Setenv("HEARTH_EMBEROPS_CLIENT_SECRET", "") }, "HEARTH_EMBEROPS_CLIENT_ID and"},
		"no sso": {func(t *testing.T) {
			t.Setenv("HEARTH_OIDC_ISSUER", "")
			t.Setenv("HEARTH_OIDC_CLIENT_ID", "")
			t.Setenv("HEARTH_OIDC_CLIENT_SECRET", "")
		}, "needs single sign-on"},
		"no key":       {func(t *testing.T) { t.Setenv("HEARTH_ENCRYPTION_KEY", "") }, "HEARTH_ENCRYPTION_KEY is required"},
		"bad ttl":      {func(t *testing.T) { t.Setenv("HEARTH_EMBEROPS_CACHE_TTL", "1h") }, "HEARTH_EMBEROPS_CACHE_TTL"},
		"bad currency": {func(t *testing.T) { t.Setenv("HEARTH_EMBEROPS_CURRENCY_PER_CENT", "-1") }, "HEARTH_EMBEROPS_CURRENCY_PER_CENT"},
		"audience":     {func(t *testing.T) { t.Setenv("HEARTH_EMBEROPS_AUDIENCE", "hearth") }, "must not be the browser login"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			emberopsEnv(t)
			c.mutate(t)
			_, err := Load()
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("want error containing %q, got %v", c.want, err)
			}
		})
	}
}

func TestBackendPostgresRejectsEmberOPSSettings(t *testing.T) {
	validEnv(t)
	t.Setenv("HEARTH_EMBEROPS_URL", "https://ops.example.com")
	_, err := Load()
	if err == nil || !strings.Contains(err.Error(), "HEARTH_EMBEROPS_URL is set but HEARTH_BACKEND") {
		t.Fatalf("got %v", err)
	}
}

// Garage is what an install gets when it says nothing.
func TestStorageBackendDefaultsToGarage(t *testing.T) {
	validEnv(t)
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.StorageBackend != "garage" || cfg.Blob().Backend != "garage" {
		t.Fatalf("default backend is %q, want garage", cfg.StorageBackend)
	}
}

// Azure and Google need none of the S3 settings, and the S3 ones are not asked
// for when they are not in use.
func TestAzureNeedsItsOwnSettingsOnly(t *testing.T) {
	t.Setenv("HEARTH_PUBLIC_BASE_URL", "https://hearth.example.com")
	t.Setenv("HEARTH_DATABASE_URL", "postgres://u:p@db:5432/hearth")
	t.Setenv("HEARTH_STORAGE_BACKEND", "azure")
	if _, err := Load(); err == nil || !strings.Contains(err.Error(), "HEARTH_AZURE_ACCOUNT") || !strings.Contains(err.Error(), "HEARTH_AZURE_KEY") {
		t.Fatalf("azure with nothing set should name its account and key, got %v", err)
	}
	t.Setenv("HEARTH_AZURE_ACCOUNT", "acct")
	t.Setenv("HEARTH_AZURE_KEY", "a2V5")
	t.Setenv("HEARTH_STORAGE_BUCKET", "hearth-files")
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if b := cfg.Blob(); b.Backend != "azure" || b.AzureAccount != "acct" || b.Bucket != "hearth-files" {
		t.Fatalf("%+v", b)
	}
}

func TestGCSNeedsNoCredentialsInTheEnvironment(t *testing.T) {
	t.Setenv("HEARTH_PUBLIC_BASE_URL", "https://hearth.example.com")
	t.Setenv("HEARTH_DATABASE_URL", "postgres://u:p@db:5432/hearth")
	t.Setenv("HEARTH_STORAGE_BACKEND", "GCS")
	if _, err := Load(); err != nil {
		t.Fatalf("gcs with application default credentials was refused: %v", err)
	}
	t.Setenv("HEARTH_GCS_CREDENTIALS_FILE", "/nonexistent/key.json")
	if _, err := Load(); err == nil || !strings.Contains(err.Error(), "HEARTH_GCS_CREDENTIALS_FILE") {
		t.Fatalf("an unreadable credentials file should be named, got %v", err)
	}
}

func TestUnknownStorageBackendIsRefused(t *testing.T) {
	validEnv(t)
	t.Setenv("HEARTH_STORAGE_BACKEND", "tape")
	if _, err := Load(); err == nil || !strings.Contains(err.Error(), "HEARTH_STORAGE_BACKEND") {
		t.Fatalf("got %v", err)
	}
}

// The old bucket name still works, and the new one wins.
func TestBucketNames(t *testing.T) {
	validEnv(t)
	t.Setenv("HEARTH_S3_BUCKET", "old")
	cfg, _ := Load()
	if cfg.S3Bucket != "old" {
		t.Fatalf("HEARTH_S3_BUCKET ignored: %q", cfg.S3Bucket)
	}
	t.Setenv("HEARTH_STORAGE_BUCKET", "new")
	cfg, _ = Load()
	if cfg.S3Bucket != "new" {
		t.Fatalf("HEARTH_STORAGE_BUCKET should win: %q", cfg.S3Bucket)
	}
}

// The migration reads its source from the same names under HEARTH_SRC_.
func TestLoadStorageReadsAPrefix(t *testing.T) {
	t.Setenv("HEARTH_SRC_STORAGE_BACKEND", "s3")
	t.Setenv("HEARTH_SRC_S3_ENDPOINT", "minio:9000")
	t.Setenv("HEARTH_SRC_S3_PUBLIC_ENDPOINT", "minio:9000")
	t.Setenv("HEARTH_SRC_S3_ACCESS_KEY", "a")
	t.Setenv("HEARTH_SRC_S3_SECRET_KEY", "b")
	t.Setenv("HEARTH_SRC_S3_BUCKET", "hearth")
	c, err := LoadStorage("HEARTH_SRC_")
	if err != nil || c.Backend != "s3" || c.Endpoint != "minio:9000" || c.Bucket != "hearth" {
		t.Fatalf("%+v %v", c, err)
	}
	if _, err := LoadStorage("HEARTH_NOPE_"); err == nil || !strings.Contains(err.Error(), "HEARTH_NOPE_S3_ENDPOINT") {
		t.Fatalf("a missing prefix should name what it looked for: %v", err)
	}
}

func TestLoadChecksTheAreaApps(t *testing.T) {
	validEnv(t)
	t.Setenv("HEARTH_FORMS_URL", "forms.example.com")
	t.Setenv("HEARTH_SOCIAL_API_KEY", "k")
	_, err := Load()
	if err == nil || !strings.Contains(err.Error(), "HEARTH_FORMS_URL must start with") || !strings.Contains(err.Error(), "HEARTH_SOCIAL_URL and its credentials") {
		t.Fatalf("want both area mistakes reported, got %v", err)
	}
	t.Setenv("HEARTH_FORMS_URL", "https://forms.example.com")
	t.Setenv("HEARTH_FORMS_API_KEY", "k")
	t.Setenv("HEARTH_SOCIAL_URL", "https://social.example.com")
	cfg, err := Load()
	if err != nil || cfg.FormsURL == "" || cfg.SocialAPIKey != "k" {
		t.Fatalf("a complete pair loads: %v", err)
	}
}

func oidcEnv(t *testing.T) {
	t.Helper()
	validEnv(t)
	t.Setenv("HEARTH_OIDC_ISSUER", "https://vord.example.com/realms/fireball")
	t.Setenv("HEARTH_OIDC_CLIENT_ID", "hearth")
	t.Setenv("HEARTH_OIDC_CLIENT_SECRET", "x")
}

// The sign-in form is on by default, so an install that uses local accounts keeps its door.
func TestLocalLoginFormDefaultsOn(t *testing.T) {
	validEnv(t)
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.LocalLoginForm {
		t.Fatal("the local sign-in form is off by default; installs that use local accounts would lose their door")
	}
}

// An install whose only way in is its provider turns the form off, and names the provider on the button.
func TestLocalLoginFormCanBeTurnedOffWithAProvider(t *testing.T) {
	oidcEnv(t)
	t.Setenv("HEARTH_LOCAL_LOGIN_FORM", "false")
	t.Setenv("HEARTH_OIDC_NAME", " Vord ")
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.LocalLoginForm || cfg.OIDCName != "Vord" {
		t.Fatalf("LocalLoginForm=%v OIDCName=%q", cfg.LocalLoginForm, cfg.OIDCName)
	}
}

// With the form off and no provider there is nothing on the page, so that is refused at startup.
func TestLocalLoginFormOffNeedsAProvider(t *testing.T) {
	validEnv(t)
	t.Setenv("HEARTH_LOCAL_LOGIN_FORM", "false")
	_, err := Load()
	if err == nil || !strings.Contains(err.Error(), "HEARTH_LOCAL_LOGIN_FORM") {
		t.Fatalf("err = %v, want the form setting named", err)
	}
}

func TestTheAssistantIsOffByDefaultAndNeedsAModelAndAnHTTPAddress(t *testing.T) {
	validEnv(t)
	cfg, err := Load()
	if err != nil || cfg.AssistantBaseURL != "" || cfg.AssistantModel != "" {
		t.Fatalf("default: %v %+v", err, cfg)
	}
	t.Setenv("HEARTH_ASSISTANT_BASE_URL", "http://model.ns.svc.cluster.local:11434/v1/")
	if _, err := Load(); err == nil || !strings.Contains(err.Error(), "HEARTH_ASSISTANT_MODEL") {
		t.Fatalf("a base URL with no model: %v", err)
	}
	t.Setenv("HEARTH_ASSISTANT_MODEL", "llama3.1:8b")
	t.Setenv("HEARTH_ASSISTANT_API_KEY", "k")
	cfg, err = Load()
	if err != nil || cfg.AssistantBaseURL != "http://model.ns.svc.cluster.local:11434/v1" || cfg.AssistantModel != "llama3.1:8b" || cfg.AssistantAPIKey != "k" {
		t.Fatalf("set: %v %+v", err, cfg)
	}
	t.Setenv("HEARTH_ASSISTANT_BASE_URL", "ftp://x")
	if _, err := Load(); err == nil || !strings.Contains(err.Error(), "http or https") {
		t.Fatalf("a non-http address: %v", err)
	}
}

func TestTheUniversityIsOffUntilAPlatformIsNamedAndWorksOnEitherBackend(t *testing.T) {
	validEnv(t)
	cfg, err := Load()
	if err != nil || cfg.UniversityURL != nil {
		t.Fatalf("with nothing set the University should be off: %v %v", err, cfg.UniversityURL)
	}
	t.Setenv("HEARTH_UNIVERSITY_URL", "https://ops.example.com")
	if _, err := Load(); err == nil {
		t.Fatal("a platform with no client to sign in as was accepted")
	}
	t.Setenv("HEARTH_UNIVERSITY_CLIENT_ID", "hearth-service")
	t.Setenv("HEARTH_UNIVERSITY_CLIENT_SECRET", "s3cret")
	t.Setenv("HEARTH_UNIVERSITY_ASSIGNERS", "a@x.test, b@x.test")
	t.Setenv("HEARTH_UNIVERSITY_POLL", "30s")
	cfg, err = Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.UniversityURL == nil || len(cfg.UniversityAssigners) != 2 || cfg.UniversityPoll.Seconds() != 30 {
		t.Fatalf("read as %+v", cfg.UniversityURL)
	}
	t.Setenv("HEARTH_UNIVERSITY_POLL", "1s")
	if _, err := Load(); err == nil {
		t.Fatal("a poll every second was accepted")
	}
}

func TestAClientWithNoPlatformIsAMistakeWorthStoppingOn(t *testing.T) {
	validEnv(t)
	t.Setenv("HEARTH_UNIVERSITY_CLIENT_ID", "hearth-service")
	if _, err := Load(); err == nil {
		t.Fatal("University credentials with no platform address were accepted")
	}
}

func TestTheVordRoleSyncIsOffUntilAUrlIsSetAndThenNeedsItsClient(t *testing.T) {
	validEnv(t)
	cfg, err := Load()
	if err != nil || cfg.VordSyncURL != "" {
		t.Fatalf("off by default: %v %q", err, cfg.VordSyncURL)
	}
	t.Setenv("HEARTH_VORD_SYNC_URL", "https://vord.example.com/id/")
	if _, err := Load(); err == nil {
		t.Fatal("a sync with no client was accepted")
	}
	t.Setenv("HEARTH_VORD_SYNC_CLIENT_ID", "hearth-executive-sync")
	t.Setenv("HEARTH_VORD_SYNC_CLIENT_SECRET", "s")
	t.Setenv("HEARTH_VORD_SYNC_KEEP", "patrick@fireballz.ai, eric@fireballz.ai")
	cfg, err = Load()
	if err != nil || cfg.VordSyncURL != "https://vord.example.com/id" || cfg.VordSyncRole != "fireball-executive" || len(cfg.VordSyncKeep) != 2 {
		t.Fatalf("read as %+v %v", cfg.VordSyncURL, err)
	}
}

func TestEmbedOriginsAreTheNamedSitesPlusEmberOpsAndTheUniversity(t *testing.T) {
	ops, _ := url.Parse("https://ops.example.com/")
	t.Setenv("HEARTH_EMBED_ORIGINS", "https://help.example.com/path, not-a-url, ftp://x.example.com, https://ops.example.com")
	cfg := &Config{EmberOPSURL: ops, UniversityPublicURL: "https://lms.example.com"}
	got := strings.Join(embedOrigins(cfg), " ")
	if want := "https://help.example.com https://ops.example.com https://lms.example.com"; got != want {
		t.Errorf("embedOrigins = %q, want %q", got, want)
	}
}

// Load must give the University's address its place in the origins: it was read after the list was made, so the University site could
// neither frame the chat nor call the search.
func TestLoadPutsTheUniversityAmongTheEmbedOrigins(t *testing.T) {
	validEnv(t)
	t.Setenv("HEARTH_UNIVERSITY_PUBLIC_URL", "https://university.example.com/")
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.Join(cfg.EmbedOrigins, " "), "https://university.example.com") {
		t.Fatalf("origins %v", cfg.EmbedOrigins)
	}
}

func TestEmberOPSInternalURL(t *testing.T) {
	emberopsEnv(t)
	t.Setenv("HEARTH_EMBEROPS_INTERNAL_URL", "http://emberops-web.emberops-next.svc:8000/")
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.EmberOPSInternalURL == nil || cfg.EmberOPSInternalURL.String() != "http://emberops-web.emberops-next.svc:8000" {
		t.Fatalf("internal url = %v", cfg.EmberOPSInternalURL)
	}
	if cfg.EmberOPSURL.String() != "https://ops.example.com" {
		t.Fatalf("public url = %v", cfg.EmberOPSURL)
	}
	t.Setenv("HEARTH_EMBEROPS_INTERNAL_URL", "ops")
	if _, err := Load(); err == nil {
		t.Fatal("a relative internal url must be refused")
	}
}
