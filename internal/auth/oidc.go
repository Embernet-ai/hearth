package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/Embernet-ai/hearth/internal/platform/tokens"
	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"golang.org/x/oauth2"
)

// OIDCConfig configures single sign-on.
//
// Deliberately generic. Nothing here names a vendor, because an identity
// provider is an identity provider: this works against Entra, Keycloak,
// Authentik, Zitadel, or something built in-house, and picking one to hardcode
// would be a choice to regret the day it changes.
type OIDCConfig struct {
	// Issuer is the discovery URL. Everything else is fetched from it, so a
	// provider that moves an endpoint does not need a code change here.
	Issuer       string
	ClientID     string
	ClientSecret string
	RedirectURL  string

	// Scopes beyond openid. Defaults to profile and email.
	Scopes []string

	// AllowedDomains restricts sign-in to these email domains.
	//
	// Empty means ANY identity the provider vouches for is accepted, which
	// includes guest accounts invited for unrelated reasons. That is almost
	// never what anybody means, so it is logged loudly at startup.
	AllowedDomains []string

	// RequiredRoles restricts sign-in to identities carrying one of these
	// roles or groups. Empty disables the check.
	//
	// A domain check answers "is this person from our company". It cannot
	// answer "should this person be in this application", and on a shared
	// identity provider those are different questions: every employee has an
	// address at the domain, and only some of them belong here.
	//
	// Matched against realm roles, client roles and groups together, because
	// providers disagree about where this belongs and an operator should not
	// have to know which claim their own provider chose. Keycloak puts realm
	// roles in realm_access.roles and groups in a groups claim; Entra uses
	// roles. All are accepted, any one match is enough.
	RequiredRoles []string

	// RequiredOrg is the alias of the one Organization whose members may sign in. The sign-in asks for the scope organization:<alias>
	// (Keycloak refuses it for a person who is not a member) and the token's organization claim has to name it. Empty disables the check.
	RequiredOrg string

	// GuestRoles and GuestDomains let somebody from outside the company in as a guest: an identity that does not
	// pass the staff checks above, carries one of GuestRoles, and has an address at one of GuestDomains. A guest is
	// a contractor account that holds no org-wide access, so it reaches only what was shared with it. An identity
	// that passes the staff checks is staff, whatever else it carries. Either empty turns guests off, and a guest
	// is never admitted on a role alone: the domain list must name where the customer's people sign in from.
	GuestRoles   []string
	GuestDomains []string

	// Provider selects a preset for a business identity provider: "microsoft" (Entra ID) or "google" (Workspace).
	// Empty is the generic path above, unchanged. A preset does not add a second sign-in: it fills in the issuer,
	// adds the checks that provider needs and the claims it puts things in, and everything after that is this code.
	Provider string

	// Tenant is Entra's directory id, or "organizations" to accept work accounts from any tenant (with
	// AllowedTenants naming which). Microsoft only; with it set, Issuer is derived and need not be given.
	Tenant string
	// AllowedTenants limits a multi-tenant sign-in to these directory ids. Empty with Tenant "organizations"
	// accepts any work or school account, which is logged loudly at startup.
	AllowedTenants []string

	// HostedDomain is the Workspace domain every Google account must belong to. Checked against the id token's hd
	// claim, which Google sets only for a Workspace account: a request parameter restricts nothing, a claim in a
	// signed token does. Google only, and required for it.
	HostedDomain string

	// RoleMap gives a capability to anybody whose token carries a group or role, and takes it back at the next
	// sign-in when they no longer do: claim value to capability name (people, agents, audit, finance, time_all).
	// Never super_admin, and never applied to the person who claimed the installation.
	RoleMap map[string]string

	// graphBase and authorityBase are overridden by the tests.
	graphBase     string
	authorityBase string
}

// authority is Entra's sign-in host.
func (c OIDCConfig) authority() string {
	if c.authorityBase != "" {
		return c.authorityBase
	}
	return entraBase
}

// Microsoft and Google issuers.
const (
	entraBase    = "https://login.microsoftonline.com"
	googleIssuer = "https://accounts.google.com"
)

// multiTenant reports a Microsoft sign-in that is not pinned to one directory.
func (c OIDCConfig) multiTenant() bool {
	t := strings.ToLower(c.Tenant)
	return c.Provider == "microsoft" && (t == "organizations" || t == "common")
}

// Resolve fills in what a preset implies. It is called once, before Enabled, so a preset needs only a client id and
// secret and the one fact about the organisation.
func (c OIDCConfig) Resolve() (OIDCConfig, error) {
	switch c.Provider {
	case "":
		return c, nil
	case "microsoft":
		if c.Tenant == "" {
			return c, errors.New("auth: the Microsoft preset needs HEARTH_MICROSOFT_TENANT, a directory id or \"organizations\"")
		}
		if c.Issuer == "" {
			c.Issuer = c.authority() + "/" + strings.ToLower(c.Tenant) + "/v2.0"
		}
		if len(c.Scopes) == 0 {
			// User.Read lets Hearth ask Microsoft for a person's groups when there are too many to fit in the token.
			c.Scopes = []string{oidc.ScopeOpenID, "profile", "email", "User.Read"}
		}
	case "google":
		if c.HostedDomain == "" {
			return c, errors.New("auth: the Google preset needs HEARTH_GOOGLE_HOSTED_DOMAIN, the Workspace domain people sign in from")
		}
		if c.Issuer == "" {
			c.Issuer = googleIssuer
		}
	default:
		return c, fmt.Errorf("auth: HEARTH_OIDC_PROVIDER %q is not microsoft or google", c.Provider)
	}
	return c, nil
}

// Enabled reports whether SSO is configured.
//
// All three of issuer, client id and secret are required TOGETHER. A partial
// configuration is treated as absent rather than half-applied, because a
// half-configured provider fails at login time rather than at startup, which is
// a far worse place to find out.
func (c OIDCConfig) Enabled() bool {
	return c.Issuer != "" && c.ClientID != "" && c.ClientSecret != ""
}

// OIDC is the relying party.
type OIDC struct {
	cfg      OIDCConfig
	provider *oidc.Provider
	oauth    oauth2.Config
	verifier *oidc.IDTokenVerifier
	svc      *Service
	secure   bool
	// OnSignIn, when set, runs after the identity is linked to a person and before the session starts, for what has
	// to exist before that person's first page: with the EmberOPS back end, their User and Employee there. It must
	// not fail the sign-in; whatever it cannot do it logs. The sign-in waits for it no longer than SignInGrace (see
	// runOnSignIn): a slow back end finishes in the background and never holds the person on the sign-in page.
	OnSignIn func(ctx context.Context, orgID, principalID string)
	// SignInGrace is how long the sign-in waits on OnSignIn. Zero means DefaultSignInGrace.
	SignInGrace time.Duration
}

// DefaultSignInGrace is how long a sign-in waits for OnSignIn before it carries on and lets the hook finish behind it. A back end that
// answers well inside it (the usual case) is still done before the first page; one that is down or slow cannot make the person wait
// for the hook's own timeout, which is what made a first sign-in answer in 21 s and Chat open on "Hearth took too long to answer".
const DefaultSignInGrace = 2 * time.Second

// runOnSignIn runs OnSignIn and waits for it at most SignInGrace. The hook keeps running after that on a context that is not tied to the
// request, so the work still completes (the hook sets its own timeout) while the person is already in.
func (o *OIDC) runOnSignIn(ctx context.Context, orgID, principalID string) {
	if o.OnSignIn == nil {
		return
	}
	grace := o.SignInGrace
	if grace <= 0 {
		grace = DefaultSignInGrace
	}
	done := make(chan struct{})
	bg := context.WithoutCancel(ctx)
	go func() {
		defer close(done)
		o.OnSignIn(bg, orgID, principalID)
	}()
	t := time.NewTimer(grace)
	defer t.Stop()
	select {
	case <-done:
	case <-t.C:
	}
}

// NewOIDC performs discovery against the issuer.
//
// Discovery happens at startup so a wrong issuer fails there, loudly, rather
// than on the first person's first login attempt.
func NewOIDC(ctx context.Context, svc *Service, cfg OIDCConfig, secure bool) (*OIDC, error) {
	cfg, err := cfg.Resolve()
	if err != nil {
		return nil, err
	}
	if !cfg.Enabled() {
		return nil, errors.New("auth: OIDC is not fully configured")
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	// Discovery, and every later key set fetch the provider makes, go through a client with a timeout: the library
	// falls back to http.DefaultClient, which waits forever on a slow identity provider.
	ctx = oidc.ClientContext(ctx, idpClient)

	// A multi-tenant Entra authority publishes a templated issuer ({tenantid}), which the discovery check refuses
	// unless told it is expected. Each token's own issuer is then checked by hand against its tid claim.
	discoverCtx := ctx
	if cfg.multiTenant() {
		discoverCtx = oidc.InsecureIssuerURLContext(ctx, cfg.authority()+"/{tenantid}/v2.0")
	}
	provider, err := oidc.NewProvider(discoverCtx, strings.TrimSuffix(cfg.Issuer, "/"))
	if err != nil {
		return nil, fmt.Errorf("auth: OIDC discovery against %s: %w", cfg.Issuer, err)
	}

	scopes := cfg.Scopes
	if len(scopes) == 0 {
		scopes = []string{oidc.ScopeOpenID, "profile", "email"}
	}
	if cfg.RequiredOrg != "" {
		scopes = append(append([]string{}, scopes...), "organization:"+cfg.RequiredOrg)
	}

	return &OIDC{
		cfg:      cfg,
		provider: provider,
		svc:      svc,
		secure:   secure,
		oauth: oauth2.Config{
			ClientID:     cfg.ClientID,
			ClientSecret: cfg.ClientSecret,
			RedirectURL:  cfg.RedirectURL,
			Endpoint:     provider.Endpoint(),
			Scopes:       scopes,
		},
		verifier: provider.Verifier(&oidc.Config{ClientID: cfg.ClientID, SkipIssuerCheck: cfg.multiTenant()}),
	}, nil
}

const (
	stateCookie = "hearth_oidc_state"
	stateTTL    = 10 * time.Minute
)

// Start redirects the browser to the identity provider.
//
// state, nonce and a PKCE verifier are generated per attempt and held in a
// short-lived cookie. state stops an attacker feeding a victim their own
// authorisation code; nonce ties the returned id token to this request; PKCE
// stops a stolen code being exchanged by anyone but us.
func (o *OIDC) Start(w http.ResponseWriter, r *http.Request) {
	state := randomToken()
	nonce := randomToken()
	verifier := oauth2.GenerateVerifier()

	// All three travel together, so a mismatched callback fails closed.
	http.SetCookie(w, &http.Cookie{
		Name:     stateCookie,
		Value:    state + "." + nonce + "." + verifier,
		Path:     "/",
		HttpOnly: true,
		Secure:   o.secure,
		SameSite: http.SameSiteLaxMode,
		Expires:  time.Now().Add(stateTTL),
	})

	opts := []oauth2.AuthCodeOption{oidc.Nonce(nonce), oauth2.S256ChallengeOption(verifier)}
	if o.cfg.Provider == "google" {
		// Narrows Google's account chooser to the domain. A hint for the person; the claim is checked on return.
		opts = append(opts, oauth2.SetAuthURLParam("hd", o.cfg.HostedDomain))
	}
	http.Redirect(w, r, o.oauth.AuthCodeURL(state, opts...), http.StatusFound)
}

// Callback completes the flow and starts a session.
func (o *OIDC) Callback(ctx context.Context, w http.ResponseWriter, r *http.Request) error {
	c, err := r.Cookie(stateCookie)
	if err != nil {
		return errors.New("auth: no sign-in was in progress")
	}
	// Clear it immediately: one attempt per cookie, so a replayed callback
	// cannot reuse it.
	http.SetCookie(w, &http.Cookie{
		Name: stateCookie, Value: "", Path: "/", MaxAge: -1,
		HttpOnly: true, Secure: o.secure, SameSite: http.SameSiteLaxMode,
	})

	parts := strings.Split(c.Value, ".")
	if len(parts) != 3 {
		return errors.New("auth: malformed sign-in state")
	}
	wantState, wantNonce, verifier := parts[0], parts[1], parts[2]

	if r.URL.Query().Get("state") != wantState {
		return errors.New("auth: sign-in state did not match")
	}
	if errParam := r.URL.Query().Get("error"); errParam != "" {
		return fmt.Errorf("auth: identity provider returned %s: %s",
			errParam, r.URL.Query().Get("error_description"))
	}

	token, err := o.oauth.Exchange(context.WithValue(ctx, oauth2.HTTPClient, idpClient), r.URL.Query().Get("code"),
		oauth2.VerifierOption(verifier))
	if err != nil {
		return fmt.Errorf("auth: exchange code: %w", err)
	}

	rawID, ok := token.Extra("id_token").(string)
	if !ok {
		return errors.New("auth: no id token in the response")
	}
	idToken, err := o.verifier.Verify(ctx, rawID)
	if err != nil {
		return fmt.Errorf("auth: verify id token: %w", err)
	}
	if idToken.Nonce != wantNonce {
		return errors.New("auth: id token nonce did not match")
	}

	var claims struct {
		Subject  string `json:"sub"`
		Email    string `json:"email"`
		Verified *bool  `json:"email_verified"`
		Name     string `json:"name"`
		// Entra puts the stable object id here. Preferred over sub where
		// present, because sub is pairwise per application: the same human
		// signing into a second app gets a different sub, and linking on it
		// would strand them with two accounts.
		OID string `json:"oid"`

		// Where the providers put authorisation. Keycloak: realm_access for
		// realm roles, resource_access for per-client ones, groups for group
		// membership. Entra: roles.
		RealmAccess struct {
			Roles []string `json:"roles"`
		} `json:"realm_access"`
		ResourceAccess map[string]struct {
			Roles []string `json:"roles"`
		} `json:"resource_access"`
		Groups []string `json:"groups"`
		Roles  []string `json:"roles"`

		// Entra: the directory the account signed in from, the username Entra always sends (email is optional
		// there), and the marker that says the group list was too long to fit and has to be asked for.
		TenantID   string `json:"tid"`
		Username   string `json:"preferred_username"`
		ClaimNames struct {
			Groups string `json:"groups"`
		} `json:"_claim_names"`
		// Google: the Workspace domain, set only for a Workspace account.
		HostedDomain string `json:"hd"`
		// Keycloak organizations: {"<alias>": {...}}, or a list of aliases.
		Organization json.RawMessage `json:"organization"`
	}
	if err := idToken.Claims(&claims); err != nil {
		return fmt.Errorf("auth: read claims: %w", err)
	}

	subject := claims.OID
	if subject == "" {
		subject = claims.Subject
	}
	if subject == "" {
		return errors.New("auth: identity provider returned no stable subject")
	}

	if err := checkOrganization(o.cfg.RequiredOrg, claims.Organization); err != nil {
		return err
	}
	email := strings.ToLower(strings.TrimSpace(claims.Email))
	if email == "" && o.cfg.Provider == "microsoft" {
		email = strings.ToLower(strings.TrimSpace(claims.Username))
	}
	if err := o.checkProvider(idToken.Issuer, claims.TenantID, claims.HostedDomain, claims.Verified); err != nil {
		return err
	}
	guestOn := len(o.cfg.GuestRoles) > 0 && len(o.cfg.GuestDomains) > 0
	domErr := o.checkDomain(email)
	if domErr != nil && !guestOn {
		return domErr
	}

	groups := claims.Groups
	if claims.ClaimNames.Groups != "" && o.cfg.Provider == "microsoft" {
		more, err := o.overageGroups(ctx, token)
		if err != nil {
			// A required role or a mapping cannot be judged without the list, so this fails the sign-in rather than
			// quietly treating a person with many groups as having none.
			return err
		}
		groups = append(groups, more...)
	}

	roleErr := o.checkRoles(claims.RealmAccess.Roles, claims.ResourceAccess, groups, claims.Roles)
	guestSignIn := false
	if domErr != nil || roleErr != nil {
		// Not staff. Only a guest can still come in, and then only when the identity says so by role and by domain.
		if !guestOn || !o.guestAllowed(email, claims.RealmAccess.Roles, claims.ResourceAccess, groups, claims.Roles) {
			if domErr != nil {
				return domErr
			}
			return roleErr
		}
		guestSignIn = true
	}

	principalID, orgID, guest, err := o.link(ctx, idToken.Issuer, subject, email, claims.Name, guestSignIn)
	if err != nil {
		return err
	}
	if guest {
		// A guest is never given a role mapping, an EmberOPS account or its Vord tokens: it is outside the company.
		return o.svc.Create(ctx, w, r, orgID, principalID)
	}
	// The provider's word on the staff role is kept at every sign-in, whether or not a role map is set.
	if err := o.svc.RecordStaffRole(ctx, principalID, heldValues(claims.RealmAccess.Roles, claims.ResourceAccess, groups, claims.Roles)[StaffRole]); err != nil {
		return err
	}
	if len(o.cfg.RoleMap) > 0 {
		held := heldValues(claims.RealmAccess.Roles, claims.ResourceAccess, groups, claims.Roles)
		if err := o.svc.ApplyIdPRoles(ctx, orgID, principalID, wantedCapabilities(o.cfg.RoleMap, held)); err != nil {
			return err
		}
	}
	o.runOnSignIn(ctx, orgID, principalID)
	if o.svc.VordTokensEnabled() {
		return o.svc.CreateWithTokens(ctx, w, r, orgID, principalID, token)
	}
	return o.svc.Create(ctx, w, r, orgID, principalID)
}

// OAuth is the client the sign-in uses, for refreshing a person's tokens as
// that same client.
func (o *OIDC) OAuth() *oauth2.Config { return &o.oauth }

// checkOrganization enforces the required Organization: the token's organization claim has to name it. Keycloak writes the claim as an object
// keyed by alias, and some setups as a list of aliases; both are read. No required Organization, no check. Vague to the person, as the others are.
func checkOrganization(required string, claim json.RawMessage) error {
	if required == "" {
		return nil
	}
	var byAlias map[string]json.RawMessage
	if json.Unmarshal(claim, &byAlias) == nil {
		if _, ok := byAlias[required]; ok {
			return nil
		}
	}
	var list []string
	if json.Unmarshal(claim, &list) == nil {
		for _, a := range list {
			if a == required {
				return nil
			}
		}
	}
	return errors.New("auth: this account is not permitted to sign in")
}

// checkDomain enforces the allowed-domain list.
func (o *OIDC) checkDomain(email string) error {
	if len(o.cfg.AllowedDomains) == 0 {
		return nil
	}
	at := strings.LastIndex(email, "@")
	if at < 0 {
		return errors.New("auth: no email address was provided by the identity provider")
	}
	domain := email[at+1:]
	for _, allowed := range o.cfg.AllowedDomains {
		if strings.EqualFold(domain, allowed) {
			return nil
		}
	}
	// Deliberately vague to the user, specific in the log. Telling a stranger
	// which domains are permitted is a small disclosure with no upside.
	return fmt.Errorf("auth: %s is not permitted to sign in", email)
}

// link finds or creates the principal behind a federated identity.
//
// Matching is on (issuer, subject), NEVER on email. An address is mutable:
// people marry, and domains get acquired. Keying on it means a rename silently
// creates a second account, or worse, hands somebody an account that used to
// belong to a colleague whose old address was recycled.
//
// Email is still used ONCE, to adopt an existing local account on first
// federated sign-in, so that turning on SSO does not strand everybody's history
// behind a second identity.
//
// asGuest is true when the identity got in only as a guest. A new person then becomes a guest account, never an
// organisation member, and an existing staff account is never signed in through the guest door: that would give a
// colleague who lost the staff role a guest's session under their old account. The last result is whether the
// principal is a guest. An identity that passes the staff checks does not change it: promoting a guest is somebody's
// decision on the people page, never a side effect of a sign-in.
func (o *OIDC) link(ctx context.Context, issuer, subject, email, name string, asGuest bool) (string, string, bool, error) {
	var principalID, orgID string
	var isGuest bool

	err := o.svc.db.QueryRow(ctx, `
		SELECT ui.principal_id::text, p.org_id::text, p.guest
		FROM user_identities ui
		JOIN principals p ON p.id = ui.principal_id
		WHERE ui.issuer = $1 AND ui.subject = $2`, issuer, subject).
		Scan(&principalID, &orgID, &isGuest)
	if err == nil {
		if asGuest && !isGuest {
			return "", "", false, errGuestDoorStaff
		}
		// Refresh the display copy of the address; it is informational only.
		_, _ = o.svc.db.Exec(ctx,
			`UPDATE user_identities SET email = $1, updated_at = now()
			 WHERE issuer = $2 AND subject = $3`, email, issuer, subject)
		return principalID, orgID, isGuest, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return "", "", false, fmt.Errorf("auth: look up federated identity: %w", err)
	}

	tx, err := o.svc.db.Begin(ctx)
	if err != nil {
		return "", "", false, fmt.Errorf("auth: begin: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	// Adopt an existing local account with the same address, once. Not for a guest: a guest never takes over an
	// account that already belongs to somebody in the company.
	if email != "" {
		var adoptGuest bool
		err = tx.QueryRow(ctx,
			`SELECT lc.principal_id::text, lc.org_id::text, p.guest
			   FROM local_credentials lc JOIN principals p ON p.id = lc.principal_id WHERE lc.email = $1`,
			email).Scan(&principalID, &orgID, &adoptGuest)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return "", "", false, fmt.Errorf("auth: look up local account: %w", err)
		}
		if principalID != "" {
			if asGuest && !adoptGuest {
				return "", "", false, errGuestDoorStaff
			}
			isGuest = adoptGuest
		}
	}

	if principalID == "" {
		// A genuinely new person. They join the existing organisation, because
		// a self-host has one; a second org would be a silent tenancy split.
		// Playgrounds are organisations too, and never the one to join.
		if err := tx.QueryRow(ctx,
			`SELECT id::text FROM orgs WHERE playground_of IS NULL ORDER BY created_at LIMIT 1`).Scan(&orgID); err != nil {
			return "", "", false, fmt.Errorf("auth: no organisation exists to join: %w", err)
		}
		display := name
		if display == "" {
			display = email
		}
		principalID = uuid.NewString()
		// A guest is a contractor account that is also marked guest: no org-wide access, and only what was shared.
		if _, err := tx.Exec(ctx,
			`INSERT INTO principals (id, org_id, kind, display_name, contractor, guest) VALUES ($1,$2,'user',$3,$4,$4)`,
			principalID, orgID, display, asGuest); err != nil {
			return "", "", false, fmt.Errorf("auth: create principal: %w", err)
		}
		isGuest = asGuest
	}

	if _, err := tx.Exec(ctx, `
		INSERT INTO user_identities (principal_id, issuer, subject, email)
		VALUES ($1,$2,$3,$4)
		ON CONFLICT (issuer, subject) DO UPDATE SET email = EXCLUDED.email, updated_at = now()`,
		principalID, issuer, subject, email); err != nil {
		return "", "", false, fmt.Errorf("auth: record federated identity: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return "", "", false, fmt.Errorf("auth: commit: %w", err)
	}
	return principalID, orgID, isGuest, nil
}

// errGuestDoorStaff is a sign-in through the guest door by an identity that already has a staff account here.
var errGuestDoorStaff = errors.New("auth: this account is not permitted to sign in")

// guestAllowed reports whether an identity that failed the staff checks may come in as a guest: it holds one of the
// guest roles, wherever the provider put it, and its address is at one of the guest domains.
func (o *OIDC) guestAllowed(email string, realm []string, resource map[string]struct {
	Roles []string `json:"roles"`
}, groups, roles []string) bool {
	at := strings.LastIndex(email, "@")
	if at < 0 {
		return false
	}
	domain := email[at+1:]
	inDomain := false
	for _, d := range o.cfg.GuestDomains {
		if strings.EqualFold(strings.TrimSpace(d), domain) {
			inDomain = true
		}
	}
	if !inDomain {
		return false
	}
	held := heldValues(realm, resource, groups, roles)
	for _, want := range o.cfg.GuestRoles {
		if held[strings.ToLower(strings.TrimSpace(want))] {
			return true
		}
	}
	return false
}

func randomToken() string {
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		// crypto/rand does not fail in practice. Falling back to something
		// predictable would defeat the point of state and nonce entirely, so
		// derive from time and let the mismatch fail closed instead.
		sum := sha256.Sum256([]byte(time.Now().String()))
		return base64.RawURLEncoding.EncodeToString(sum[:16])
	}
	return base64.RawURLEncoding.EncodeToString(b)
}

// checkRoles enforces the required-role list.
//
// Every place a provider might have put it is gathered and matched together.
// That is deliberate: an operator configuring HEARTH_OIDC_REQUIRED_ROLES knows
// the name of the role their identity team created, and should not also have to
// know whether their provider files it under realm_access, resource_access,
// groups, or roles. Getting that wrong fails closed at login, which is the
// worst place to discover a configuration detail.
//
// Group paths are matched on their last segment as well as in full, so
// "/Fireball/fireball-staff" satisfies a requirement for "fireball-staff". A
// provider that emits full paths should not force the config to encode a
// hierarchy that can be reorganised.
func (o *OIDC) checkRoles(realm []string, resource map[string]struct {
	Roles []string `json:"roles"`
}, groups, roles []string) error {
	if len(o.cfg.RequiredRoles) == 0 {
		return nil
	}

	held := heldValues(realm, resource, groups, roles)

	for _, want := range o.cfg.RequiredRoles {
		if held[strings.ToLower(strings.TrimSpace(want))] {
			return nil
		}
	}
	// Vague to the user, specific in the log, same as the domain check. Naming
	// the role a stranger lacks tells them what to go and ask for.
	return errors.New("auth: this account is not permitted to sign in")
}

// ErrNotBound means a Vord identity has no Hearth account linked to it.
var ErrNotBound = errors.New("auth: that identity is not linked to a Hearth account")

// ResolveFederated finds the Hearth person a Vord identity is linked to, for
// a bearer token (internal/mcpserver).
//
// Lookup only, on purpose: link() above creates an account on a first browser
// sign-in, which is right for a person at the login page and wrong for a
// token -- a token for somebody who has never signed in to Hearth is refused,
// not turned into an account. The person must be active, and never somebody
// in a playground (those have no identities, and this says so twice).
func (s *Service) ResolveFederated(ctx context.Context, issuer, subject string) (principalID, orgID, name string, err error) {
	var status string
	err = s.db.QueryRow(ctx, `
		SELECT p.id::text, p.org_id::text, p.display_name, p.status
		FROM user_identities ui
		JOIN principals p ON p.id = ui.principal_id
		JOIN orgs o ON o.id = p.org_id AND o.playground_of IS NULL
		WHERE ui.issuer = $1 AND ui.subject = $2 AND p.kind = 'user' AND NOT p.guest`,
		strings.TrimSuffix(issuer, "/"), subject).Scan(&principalID, &orgID, &name, &status)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", "", "", ErrNotBound
	}
	if err != nil {
		return "", "", "", fmt.Errorf("auth: resolve identity: %w", err)
	}
	if status != "active" {
		return "", "", "", ErrNotBound
	}
	return principalID, orgID, name, nil
}

// ResolveByEmail finds the Hearth person an address belongs to, for the Hub
// module (internal/hubmodule) when the identity subject is not linked yet: a
// colleague who has an account here but has not signed in with Vord, or whose
// first sign-in was before the identity table existed.
//
// Lookup only, like ResolveFederated, and it links nothing: the next browser
// sign-in does that. The address is the one the core took from the verified
// Vord token. It matches a recorded Vord identity of this issuer first, then a
// local credential. An address that matches more than one person is refused
// rather than guessed at, and so is anybody inactive or in a playground.
func (s *Service) ResolveByEmail(ctx context.Context, issuer, email string) (principalID, orgID, name string, err error) {
	email = strings.ToLower(strings.TrimSpace(email))
	if email == "" {
		return "", "", "", ErrNotBound
	}
	rows, err := s.db.Query(ctx, `
		SELECT DISTINCT p.id::text, p.org_id::text, p.display_name
		FROM principals p
		JOIN orgs o ON o.id = p.org_id AND o.playground_of IS NULL
		WHERE p.kind = 'user' AND p.status = 'active' AND NOT p.guest
		  AND (EXISTS (SELECT 1 FROM user_identities ui
		                WHERE ui.principal_id = p.id AND ui.issuer = $1 AND ui.email = $2)
		    OR EXISTS (SELECT 1 FROM local_credentials lc
		                WHERE lc.principal_id = p.id AND lc.email = $2))
		LIMIT 2`, strings.TrimSuffix(issuer, "/"), email)
	if err != nil {
		return "", "", "", fmt.Errorf("auth: resolve address: %w", err)
	}
	defer rows.Close()
	n := 0
	for rows.Next() {
		n++
		if err := rows.Scan(&principalID, &orgID, &name); err != nil {
			return "", "", "", fmt.Errorf("auth: resolve address: %w", err)
		}
	}
	if err := rows.Err(); err != nil {
		return "", "", "", fmt.Errorf("auth: resolve address: %w", err)
	}
	if n != 1 {
		return "", "", "", ErrNotBound
	}
	return principalID, orgID, name, nil
}

// heldValues gathers every place a provider might have put a role or group into one lowercase set, with a group
// path also matched on its last segment.
func heldValues(realm []string, resource map[string]struct {
	Roles []string `json:"roles"`
}, groups, roles []string) map[string]bool {
	return tokens.HeldValues(realm, resource, groups, roles)
}

// wantedCapabilities is the set of capabilities the role map gives to somebody holding these values.
func wantedCapabilities(m map[string]string, held map[string]bool) []string {
	seen := map[string]bool{}
	var out []string
	for claim, capability := range m {
		if held[strings.ToLower(strings.TrimSpace(claim))] && !seen[capability] {
			seen[capability] = true
			out = append(out, capability)
		}
	}
	return out
}

// checkProvider enforces what a business preset adds to the generic checks.
func (o *OIDC) checkProvider(issuer, tid, hd string, verified *bool) error {
	switch o.cfg.Provider {
	case "microsoft":
		if tid == "" {
			return errors.New("auth: the token carries no tenant")
		}
		// The issuer is checked by hand for a multi-tenant sign-in, against the tenant the token says it came from.
		if want := o.cfg.authority() + "/" + tid + "/v2.0"; issuer != want {
			return errors.New("auth: the token's issuer does not match its tenant")
		}
		if o.cfg.multiTenant() {
			if len(o.cfg.AllowedTenants) > 0 && !containsFold(o.cfg.AllowedTenants, tid) {
				return errors.New("auth: this account is not permitted to sign in")
			}
		} else if !strings.EqualFold(tid, o.cfg.Tenant) {
			return errors.New("auth: this account is not permitted to sign in")
		}
	case "google":
		if verified != nil && !*verified {
			return errors.New("auth: the identity provider has not verified that address")
		}
		if !strings.EqualFold(hd, o.cfg.HostedDomain) {
			// Vague to the person, specific in the log, like the other refusals. A personal Gmail account has no hd.
			return errors.New("auth: this account is not permitted to sign in")
		}
	}
	return nil
}

// idpClient is every call Hearth makes to its identity provider: the token exchange, discovery and key fetches,
// and the group lookup. A hung provider fails the sign-in after 15 s instead of holding a request open.
var idpClient = &http.Client{Timeout: 15 * time.Second}

func containsFold(list []string, v string) bool {
	for _, x := range list {
		if strings.EqualFold(strings.TrimSpace(x), v) {
			return true
		}
	}
	return false
}

// overageGroups asks Microsoft Graph for a person's groups when the token could not carry them: an account in
// more than 200 groups gets a pointer instead of a list. Done as the person, with the access token this sign-in
// just produced.
func (o *OIDC) overageGroups(ctx context.Context, token *oauth2.Token) ([]string, error) {
	base := o.cfg.graphBase
	if base == "" {
		base = "https://graph.microsoft.com/v1.0"
	}
	body := strings.NewReader(`{"securityEnabledOnly":true}`)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/me/getMemberObjects", body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+token.AccessToken)
	req.Header.Set("Content-Type", "application/json")
	resp, err := idpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("auth: ask Microsoft for the account's groups: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("auth: Microsoft would not list the account's groups (%d)", resp.StatusCode)
	}
	var out struct {
		Value []string `json:"value"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&out); err != nil {
		return nil, fmt.Errorf("auth: read the account's groups: %w", err)
	}
	return out.Value, nil
}
