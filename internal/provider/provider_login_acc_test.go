package provider

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
	"github.com/ory/dockertest/v3"
	"github.com/pquerna/otp/totp"

	kuma "github.com/breml/go-uptime-kuma-client"
)

// sessionCookieName is the cookie an Uptime Kuma 3.x server keeps the session
// in. Its value is the session token of the client and the provider.
const sessionCookieName = "better-auth.session_token"

// enable2FAScript runs with node inside the Uptime Kuma 2.x container, on the
// socket.io-client the image bundles. It logs in with the JWT in KUMA_SESSION,
// turns two-factor authentication on for the account and prints the otpauth
// URI with the secret. It starts on loginRequired, which the server sends once
// it has registered its handlers: an event it gets before that is lost. The
// event names are the ones of server/server.js.
const enable2FAScript = `
const fail = (msg) => { console.error(msg); process.exit(1); };
let io;
try {
	({ io } = require("/app/node_modules/socket.io-client"));
} catch (err) {
	fail("this image has no /app/node_modules/socket.io-client, which the test drives the server with: " + err.message);
}
let pending = "loginRequired";
setTimeout(() => fail("timeout waiting for " + pending), 20000);
const socket = io("http://127.0.0.1:3001", { transports: ["websocket"], reconnection: false });
const emit = async (event, ...args) => {
	pending = event;
	const res = await new Promise((resolve) => socket.emit(event, ...args, resolve));
	if (!res.ok) fail(event + ": " + res.msg);
	return res;
};
socket.on("connect_error", (err) => fail("connect_error: " + err.message));
socket.on("disconnect", (reason) => fail("disconnected waiting for " + pending + ": " + reason));
socket.once("loginRequired", async () => {
	try {
		await emit("loginByToken", process.env.KUMA_SESSION);
		const prepared = await emit("prepare2FA", process.env.KUMA_PASSWORD);
		await emit("save2FA", process.env.KUMA_PASSWORD);
		process.stdout.write(prepared.uri, () => process.exit(0));
	} catch (err) {
		fail(String(err));
	}
});
`

// loginServer is an Uptime Kuma of its own for TestAccProviderLogin.
type loginServer struct {
	container *dockertest.Resource
	endpoint  string
	// admin is the client that set the server up. On 3.x its session ends
	// when testAccEnable2FA runs.
	admin *kuma.Client
}

// testAccStartLoginServer starts an Uptime Kuma that is removed when the test
// ends.
//
// TestAccProviderLogin turns two-factor authentication on for the admin
// account, which every other acceptance test logs in as with the password
// alone. On a server of its own that cannot break them, however the test ends,
// and its logins do not count against the login rate limit they share.
func testAccStartLoginServer(t *testing.T) *loginServer {
	t.Helper()

	pool, err := dockertest.NewPool("")
	if err != nil {
		t.Fatalf("construct docker pool: %v", err)
	}

	container, err := startKumaContainer(pool)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		purgeErr := pool.Purge(container)
		if purgeErr != nil {
			t.Errorf("purge container: %v", purgeErr)
		}
	})

	server := &loginServer{container: container, endpoint: kumaEndpoint(container)}

	server.admin, err = setupKuma(pool, server.endpoint)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		disconnectErr := server.admin.Disconnect()
		if disconnectErr != nil {
			t.Logf("disconnect admin client: %v", disconnectErr)
		}
	})

	return server
}

// awaitSignInWindow waits out the sign-in rate limit of a 3.x server, three per
// ten seconds per address. A 2.x server allows 20 logins per minute, which
// TestAccProviderLogin stays inside without waiting. A login with a session
// token is not a sign-in on 3.x.
func (s *loginServer) awaitSignInWindow() {
	if s.admin.AuthScheme() == kuma.AuthSchemeHTTP {
		time.Sleep(11 * time.Second)
	}
}

// providerConfig returns a provider block for the server with the credentials
// in attributes.
func (s *loginServer) providerConfig(attributes string) string {
	return fmt.Sprintf(`
provider "uptimekuma" {
  endpoint = %[1]q
  %[2]s
}
`, s.endpoint, attributes)
}

// testAccEnable2FA turns two-factor authentication on for the admin account and
// returns the TOTP secret, and a session token that is valid afterwards.
//
// It uses the session of server.admin, which costs no sign-in. A 3.x server
// replaces the session that confirms two-factor authentication (and the one
// that disables it) and ends the old one. From then on, use the returned token:
// the old one is no longer valid, and server.admin cannot resync, because on
// 3.x a resync reconnects with the session cookie. That is why this must never
// run on the session of outOfBandClient. On 2.x the token stays the same.
//
// The go-uptime-kuma-client keeps its two-factor management test-only, so this
// speaks to the server directly.
func testAccEnable2FA(t *testing.T, server *loginServer) (secret string, sessionToken string) {
	t.Helper()

	sessionToken = server.admin.SessionToken()

	var err error

	if server.admin.AuthScheme() == kuma.AuthSchemeHTTP {
		secret, sessionToken, err = enable2FAOverHTTP(t, server.endpoint, sessionToken)
	} else {
		secret, err = enable2FAInContainer(server.container, sessionToken)
	}

	if err != nil {
		t.Fatalf("enable two-factor authentication: %v", err)
	}

	return secret, sessionToken
}

// enable2FAInContainer runs enable2FAScript in the container of a 2.x server
// and returns the TOTP secret.
func enable2FAInContainer(container *dockertest.Resource, sessionToken string) (string, error) {
	var stdout, stderr bytes.Buffer

	exitCode, err := container.Exec([]string{"node", "-e", enable2FAScript}, dockertest.ExecOptions{
		Env:    []string{"KUMA_SESSION=" + sessionToken, "KUMA_PASSWORD=" + password},
		StdOut: &stdout,
		StdErr: &stderr,
	})
	if err != nil {
		return "", fmt.Errorf("run script: %w", err)
	}

	if exitCode != 0 {
		return "", fmt.Errorf("script exited with %d: %s", exitCode, stderr.String())
	}

	secret, err := totpSecretFromURI(stdout.String())
	if err != nil {
		return "", fmt.Errorf("script printed %d bytes, stderr %q: %w", stdout.Len(), stderr.String(), err)
	}

	return secret, nil
}

// enable2FAOverHTTP turns two-factor authentication on through the better-auth
// endpoints of a 3.x server. It returns the TOTP secret and the session token
// that replaces the given one.
func enable2FAOverHTTP(t *testing.T, baseURL string, sessionToken string) (secret string, newToken string, err error) {
	t.Helper()

	var enabled struct {
		TOTPURI string `json:"totpURI"` //nolint:tagliatelle // The name better-auth gives the field.
	}

	_, err = postBetterAuth(t, baseURL+"/api/auth/two-factor/enable", sessionToken,
		map[string]string{"password": password}, &enabled)
	if err != nil {
		return "", "", err
	}

	secret, err = totpSecretFromURI(enabled.TOTPURI)
	if err != nil {
		return "", "", fmt.Errorf("totpURI in the response of two-factor/enable: %w", err)
	}

	code, err := totp.GenerateCode(secret, time.Now())
	if err != nil {
		return "", "", fmt.Errorf("generate one-time code: %w", err)
	}

	cookies, err := postBetterAuth(t, baseURL+"/api/auth/two-factor/verify-totp", sessionToken,
		map[string]string{"code": code}, nil)
	if err != nil {
		return "", "", err
	}

	// Only the names go into the error, the values are credentials.
	cookieNames := make([]string, 0, len(cookies))

	for _, cookie := range cookies {
		if cookie.Name == sessionCookieName && cookie.Value != "" {
			return secret, cookie.Value, nil
		}

		cookieNames = append(cookieNames, cookie.Name)
	}

	return "", "", fmt.Errorf("two-factor/verify-totp set no %q cookie with a value, only the cookies %q",
		sessionCookieName, cookieNames)
}

// postBetterAuth posts body as JSON with the session cookie, decodes the
// response into result unless that is nil, and returns the cookies the server
// set.
func postBetterAuth(
	t *testing.T,
	requestURL string,
	sessionToken string,
	body map[string]string,
	result any,
) ([]*http.Cookie, error) {
	t.Helper()

	encoded, err := json.Marshal(body)
	if err != nil {
		return nil, fmt.Errorf("encode request: %w", err)
	}

	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, requestURL, bytes.NewReader(encoded))
	if err != nil {
		return nil, fmt.Errorf("create request: %w", err)
	}

	// better-auth refuses a request that changes something without an Origin.
	req.Header.Set("Origin", req.URL.Scheme+"://"+req.URL.Host)
	req.Header.Set("Content-Type", "application/json")
	// Set as is: the value of the cookie is already URL-encoded.
	req.Header.Set("Cookie", sessionCookieName+"="+sessionToken)

	httpClient := &http.Client{Timeout: 20 * time.Second}

	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("send request: %w", err)
	}

	defer func() { _ = resp.Body.Close() }()

	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("%s: read response: %w", req.URL.Path, err)
	}

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s: status %d: %s", req.URL.Path, resp.StatusCode, data)
	}

	if result != nil {
		err = json.Unmarshal(data, result)
		if err != nil {
			return nil, fmt.Errorf("%s: decode response of type %q starting with %.200q: %w",
				req.URL.Path, resp.Header.Get("Content-Type"), data, err)
		}
	}

	return resp.Cookies(), nil
}

// totpSecretFromURI returns the secret in the otpauth URI the server shows
// while two-factor authentication is set up.
func totpSecretFromURI(uri string) (string, error) {
	parsed, err := url.Parse(strings.TrimSpace(uri))
	if err != nil {
		return "", fmt.Errorf("parse otpauth uri: %w", err)
	}

	secret := parsed.Query().Get("secret")
	if secret == "" {
		return "", errors.New("the otpauth uri has no secret")
	}

	return secret, nil
}

// TestAccProviderLogin logs the provider in to a real server: with a
// `session_token`, without and with two-factor authentication enabled on the
// account, and with a `totp_secret` once it is enabled. It also covers a
// rejected session token, without and with a password to fall back on, and a
// missing `totp_secret`.
//
// The subtests depend on their order: two-factor authentication is enabled
// halfway through. Not resource.ParallelTest: every subtest configures the
// provider differently, so it needs the pooled connection to itself, see
// testAccIsolatePool.
func TestAccProviderLogin(t *testing.T) {
	if os.Getenv(resource.EnvTfAcc) == "" {
		t.Skipf("acceptance test, set %s to run it", resource.EnvTfAcc)
	}

	// Credentials from the environment would change what the provider blocks
	// below authenticate with.
	clearCredentialEnvironment(t)

	server := testAccStartLoginServer(t)

	t.Run("session token", func(t *testing.T) {
		testAccLoginSessionToken(t, server)
	})

	t.Run("invalid session token", func(t *testing.T) {
		testAccLoginFails(t, server.providerConfig(`session_token = "not-a-token-of-this-server"`),
			`Uptime Kuma rejected the session token`)
	})

	// The setup signed in to a 3.x server twice: before the admin user existed,
	// which the server refused, and after.
	server.awaitSignInWindow()

	t.Run("invalid session token with password", func(t *testing.T) {
		testAccLoginPasswordFallback(t, server)
	})

	secret, sessionToken := testAccEnable2FA(t, server)
	credentials := fmt.Sprintf("username = %q\n  password = %q", username, password)

	server.awaitSignInWindow()

	t.Run("two-factor authentication without totp secret", func(t *testing.T) {
		testAccLoginFails(t, server.providerConfig(credentials),
			`(?s)Uptime Kuma requires two-factor authentication.*totp_secret`)
	})

	server.awaitSignInWindow()

	t.Run("two-factor authentication with totp secret", func(t *testing.T) {
		// The only login with a code: a 2.x server accepts each code once. The
		// timeout leaves the client time to wait for the next one, should the
		// server refuse the first.
		testAccLoginCreatesTag(t, server.providerConfig(
			fmt.Sprintf("%s\n  totp_secret = %q\n  timeout = \"90s\"", credentials, secret),
		))
	})

	t.Run("two-factor authentication with session token", func(t *testing.T) {
		testAccLoginCreatesTag(t, server.providerConfig(fmt.Sprintf("session_token = %q", sessionToken)))
	})
}

// testAccLoginSessionToken manages resources with nothing but a session token.
// It recreates a notification deleted out of band, whose Read resyncs with the
// token: by logging in with it again on 2.x, and by reconnecting with it as the
// session cookie on 3.x. It also creates and updates `uptimekuma_settings`,
// which needs no password.
func testAccLoginSessionToken(t *testing.T, server *loginServer) {
	t.Helper()
	testAccIsolatePool(t)

	tagName := acctest.RandomWithPrefix("TestLoginTag")
	notificationName := acctest.RandomWithPrefix("TestLoginNotification")
	config := server.providerConfig(fmt.Sprintf("session_token = %q", server.admin.SessionToken())) +
		testAccProviderAPIKeyResources(tagName, notificationName)

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: config,
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(
						"uptimekuma_tag.test",
						tfjsonpath.New("name"),
						knownvalue.StringExact(tagName),
					),
				},
			},
			{
				PreConfig: func() { testAccDeleteNotificationByName(t, server.admin, notificationName) },
				Config:    config,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(
							"uptimekuma_notification_webhook.test", plancheck.ResourceActionCreate,
						),
					},
				},
			},
			{
				Config:            config + testAccKeepDataSettings(90),
				ConfigStateChecks: testAccKeepDataSettingsChecks(90),
			},
			{
				Config:            config + testAccKeepDataSettings(30),
				ConfigStateChecks: testAccKeepDataSettingsChecks(30),
			},
		},
	})
}

// testAccLoginPasswordFallback asserts that the provider logs in with the
// password when the server refuses the session token, and warns about it. It
// calls Configure itself, because terraform-plugin-testing cannot assert
// warnings.
func testAccLoginPasswordFallback(t *testing.T, server *loginServer) {
	t.Helper()
	testAccIsolatePool(t)

	str := func(value string) tftypes.Value { return tftypes.NewValue(tftypes.String, value) }

	req := provider.ConfigureRequest{Config: providerConfigValue(t, map[string]tftypes.Value{
		"endpoint":      str(server.endpoint),
		"username":      str(username),
		"password":      str(password),
		"session_token": str("not-a-token-of-this-server"),
	})}

	var resp provider.ConfigureResponse

	(&UptimeKumaProvider{}).Configure(t.Context(), req, &resp)

	if resp.Diagnostics.HasError() {
		t.Fatalf("expected the password login to take over, got %v", resp.Diagnostics.Errors())
	}

	data, ok := resp.ResourceData.(*providerData)
	if !ok || data.client == nil {
		t.Fatalf("expected Configure to hand out a client, got %T", resp.ResourceData)
	}

	if !data.client.SessionTokenRejected() {
		t.Error("expected the client to report the session token as rejected")
	}

	warnings := resp.Diagnostics.Warnings()
	if len(warnings) != 1 {
		t.Fatalf("expected exactly one warning, got %v", warnings)
	}

	want := "session token rejected, fell back to password"
	if got := warnings[0].Summary(); got != want {
		t.Errorf("expected the warning %q, got %q", want, got)
	}

	withPath, ok := warnings[0].(interface{ Path() path.Path })
	if !ok || !withPath.Path().Equal(path.Root("session_token")) {
		t.Errorf("expected the warning on session_token, got %v", warnings[0])
	}
}

// testAccLoginFails asserts that a provider configured with providerConfig
// fails to connect with an error that matches wantError.
func testAccLoginFails(t *testing.T, providerConfig string, wantError string) {
	t.Helper()
	testAccIsolatePool(t)

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: providerConfig + `
data "uptimekuma_tag" "test" {
  name = "does-not-matter"
}
`,
				ExpectError: regexp.MustCompile(wantError),
			},
		},
	})
}

// testAccLoginCreatesTag asserts that a provider configured with
// providerConfig connects and manages a tag.
func testAccLoginCreatesTag(t *testing.T, providerConfig string) {
	t.Helper()
	testAccIsolatePool(t)

	name := acctest.RandomWithPrefix("TestLoginTag")

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: providerConfig + fmt.Sprintf(`
resource "uptimekuma_tag" "test" {
  name  = %[1]q
  color = "#2563eb"
}
`, name),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(
						"uptimekuma_tag.test",
						tfjsonpath.New("name"),
						knownvalue.StringExact(name),
					),
				},
			},
		},
	})
}
