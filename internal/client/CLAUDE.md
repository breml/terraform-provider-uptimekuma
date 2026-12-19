# internal/client Package

This package provides a client abstraction layer for connecting to Uptime Kuma with built-in retry logic and connection
pooling support.

## Package Purpose

- Manages connections to the Uptime Kuma API
- Provides exponential backoff retry logic for connection reliability
- Implements connection pooling to prevent rate limiting during acceptance tests
- Abstracts client creation from provider configuration

## Files

- [client.go](client.go) - Client creation with retry logic
- [pool.go](pool.go) - Connection pooling implementation
- [request_errors.go](request_errors.go) - Matchers for the client's errors (`IsRequestConfigError`,
  `IsEndpointConfigError`, `IsUserinfoError` and `IsTLSConfigError` on `*kuma.RequestConfigError`;
  `IsRefusedRedirect` and `IsHTTPSUpgradeRedirect` on `*kuma.RedirectError`; `IsAuthSchemeProbeError`
  and `IsPermanentProbeError` on `*kuma.ProbeError`, never on message text) and `RedactURL`
- [tls.go](tls.go) - `ValidateCACertificate` (`ErrInvalidCACertificate`: every PEM block must be a
  certificate that parses), the `tls.Config` built from `CACertificate` (system pool plus the bundle; a
  system pool that does not load is an error), `IsCertificateVerificationError`, the CA digest of the
  pool mismatch message and `normalizeFingerprint` for the pool identity
- [fallback.go](fallback.go) - `PasswordFallbackCause`, the password half of a `*kuma.SessionTokenFallbackError`
- [client_test.go](client_test.go) - Client tests
- [client_retry_test.go](client_retry_test.go) - Retry decisions, through the `connectFunc` fake
- [client_auth_test.go](client_auth_test.go) - Credential options, TOTP secret check, pool identity
- [pool_test.go](pool_test.go) - Pool tests

## Key Constants

### defaultConnectTimeout

```go
const defaultConnectTimeout = 30 * time.Second
```

Applied automatically when no explicit `ConnectTimeout` is configured (or when a negative value is provided). This
prevents the provider from hanging indefinitely when Uptime Kuma is unreachable. The `effectiveTimeout` helper resolves
the configured value or falls back to `defaultConnectTimeout`. The resolved timeout is the **overall** budget for the
whole connection process (across all retry attempts and backoff). Each individual attempt is bounded by
`min(PerAttemptTimeout, remainingBudget)` via `kuma.WithConnectTimeout`. When `PerAttemptTimeout` is zero, each
attempt may use the full remaining budget.

### DefaultOperationTimeout

```go
const DefaultOperationTimeout = 60 * time.Second
```

Applied when no explicit `OperationTimeout` is configured (zero or negative), resolved by
`effectiveOperationTimeout` and passed on as `kuma.WithOperationTimeout`. It bounds the round trip of a **single**
command - the wait for the server's ack and for the update event confirming it. Without it an ack Uptime Kuma never
sends blocks the operation for as long as the caller's context lives, and Terraform gives a provider no deadline of
its own, so the apply would hang indefinitely.

Two things it is easy to get wrong about the scope:

- It is **not** limited to what happens after connecting. The login and setup that `ConnectTimeout` covers are
  commands too, so this budget bounds them as well; while connecting, the effective bound is whichever of the two
  expires first.
- The bound is on the round trip, not on the whole call. A write that has to queue behind other writes to the list it
  broadcasts spends no budget waiting its turn.

Unlike `MaxRetries`, zero means "not configured" and never "no bound". That matters because
`kuma.WithOperationTimeout` reads zero or less as an opt-out that leaves a command bounded only by the caller's
context: passing a raw zero through would restore exactly the unbounded wait this exists to prevent. A caller that
wants a very long bound configures it explicitly. The upstream client defaults to the same minute, so this constant
is about making the provider's default explicit, documented and part of the pool identity rather than about
supplying a bound that would otherwise be missing.

### defaultMaxRetries

```go
const defaultMaxRetries = 3
```

Applied when no explicit `MaxRetries` is configured (or when a negative value is provided). All retry attempts must
complete within the overall `ConnectTimeout` budget, so the default is intentionally small.

## Key Types

### Config

Configuration for Uptime Kuma client creation.

```go
type Config struct {
    Endpoint             string         // Required: Uptime Kuma server URL
    Username             string         // Optional: Login username
    Password             string         // Optional: Login password
    LogLevel             int            // Optional: Socket.IO logging level
    EnableConnectionPool bool           // For acceptance tests, enables pooling
    ConnectTimeout       time.Duration  // Overall timeout budget across all retry attempts (default: 30s)
    PerAttemptTimeout    time.Duration  // Optional per-attempt cap; defaults to remaining ConnectTimeout budget
    OperationTimeout     time.Duration  // Bound on a single operation once connected (default: 60s)
    MaxRetries           int            // Max retry attempts (default: 3)
    TOTPSecret           string         // Optional: 2FA shared secret, for kuma.WithTOTPSecret
    SessionToken         string         // Optional: token login, for kuma.WithSessionToken
    AuthScheme           kuma.AuthScheme // Optional: pinned scheme, for kuma.WithAuthScheme (default: auto)
    APIKey               string         // Optional: 3.0 API key, for kuma.WithAPIKey
    Headers              map[string]string // Optional: request headers, for kuma.WithHeaders
    UserAgent            string         // Optional: User-Agent, for kuma.WithUserAgent
    OnSessionTokenRejected func(error)  // Optional: told when the token was refused and the password took over
    CACertificate        string         // Optional: PEM CAs trusted on top of the system's, for kuma.WithTLSConfig
    CertificateFingerprint string       // Optional: pinned SHA-256 of the leaf, for kuma.WithCertificateFingerprint
}
```

**Usage Notes:**

- `Endpoint` is always required
- `Username` and `Password` are both optional or both required (not one without the other)
- `TOTPSecret` is the base32 secret of an account with two-factor authentication enabled; the
  client derives the one-time code the server asks for from it, and never sends one unless the
  server asks, so it is inert on an account without two-factor authentication. `New` rejects a
  secret that is not base32 before the first attempt and before the pool, with
  `kuma.ValidateTOTPSecret` (`kuma.ErrInvalidTOTPSecret`), because inside the retry loop it would
  be repeated as though the server were unreachable
- `SessionToken` authenticates with the credential an earlier login produced (the JWT on 2.x, the
  `better-auth.session_token` cookie on 3.x). With a `Username` and `Password` set as well, the
  token is tried first and the password login is the fallback for a token the server refuses;
  `OnSessionTokenRejected` is called for that fallback, before `New` returns
- `AuthScheme` defaults to `kuma.AuthSchemeAuto`, which detects the scheme
- `APIKey` authenticates against Uptime Kuma 3.0 with "API and MCP" enabled, and is the only
  credential: `kuma.New` rejects it next to a username/password, session token or TOTP secret. The
  client holds no session token then, and `Resync` reconnects with the key
- `Headers` go to the base URL's origin only; `kuma.New` rejects the names the client owns (Host,
  Origin, Connection, Upgrade, Accept, Accept-Encoding, Content-Type, Content-Length,
  Transfer-Encoding, TE, Trailer, Sec-WebSocket-*), invalid names or values, and an
  `Authorization: Bearer` value. `httpHeader` adds them in sorted order with `Add`. The client
  refuses any redirect that leaves the origin, http to https included
- `APIKey`, `Headers` and `UserAgent` are passed only when set (`requestHeaderOptions`)
- `CACertificate` and `CertificateFingerprint` are passed only when set (`tlsOptions`): either makes the
  client clone `http.DefaultTransport`, and `kuma.New` fails if that is not an `*http.Transport`, so
  never replace it. `New` rejects a bundle `ValidateCACertificate` refuses before the pool
  (`ErrInvalidCACertificate`, naming the block); `newClientDirect` builds the `tls.Config` once for all
  attempts. Both are part of the pool identity, the fingerprint normalised (`normalizeFingerprint`), so
  two spellings of one pin share the connection; the mismatch message shows the bundle as a `sha256:`
  digest
- Each credential option is only passed to `kuma.New` when its field is set (`connectOptions`):
  `kuma.WithTOTPSecret("")` is not inert, it fails `kuma.New`
- `TOTPSecret`, `SessionToken`, `AuthScheme`, `APIKey`, `Headers` and `UserAgent` are part of the
  pool's config identity, so an API key provider block is never handed the connection a password
  login opened. The mismatch message (`describeConfig`) redacts the endpoint, names whether each secret is set, the
  header names but not their values, and which secrets differ (`differingSecrets`, which counts
  `headers` as one), without printing any of them. `OnSessionTokenRejected`
  is not: only the Configure that opens the pooled connection hears about a fallback
- `EnableConnectionPool` is enabled during acceptance tests to prevent "login: Too frequently" errors when pooling
- `ConnectTimeout` defaults to `defaultConnectTimeout` (30s) when zero or negative; this value bounds the overall
  connection process across all retry attempts and backoff
- `PerAttemptTimeout` (when greater than zero) caps the time spent on each individual connection attempt; the effective
  per-attempt timeout is `min(PerAttemptTimeout, remainingBudget)`
- `OperationTimeout` defaults to `DefaultOperationTimeout` (60s) when zero or negative; it bounds the round trip of
  each command, including the login and setup performed while connecting, so a command Uptime Kuma never answers
  fails instead of hanging. It is part of the pool's config identity, so a second provider configuration with a
  different value is rejected rather than silently reusing the first connection

### Pool

Manages a shared Socket.IO connection for test scenarios.

```go
type Pool struct {
    mu     sync.Mutex      // Protects all fields
    client *kuma.Client    // Shared client instance
    config *Config         // Config used to create client
    refs   int             // Reference count for debugging
}
```

## Client Creation Patterns

### Pooled Connection (Provider Use)

Used by the provider in both production and testing:

```go
config := &Config{
    Endpoint:             "https://uptime-kuma.example.com",
    Username:             "admin",
    Password:             "password",
    LogLevel:             0,
    EnableConnectionPool: true,           // Always enabled by provider
    ConnectTimeout:       30 * time.Second, // overall budget; 0 uses defaultConnectTimeout
    OperationTimeout:     60 * time.Second, // per-command bound; 0 or negative uses DefaultOperationTimeout
    MaxRetries:           defaultMaxRetries, // 0 means no retries; negative uses defaultMaxRetries
}

client, err := client.New(ctx, config)
if err != nil {
    // Handle error
}
// Pool manages lifecycle - no manual Disconnect()
```

**Retry Logic:**

- Maximum 3 retry attempts (4 total attempts including first try)
- Exponential backoff: base delay 500ms, multiplied by 2^attempt
- Jitter: ±20% randomization (0.8 to 1.2 multiplier)
- Backoff capped to 30s (`maxRetryDelay`) and to the remaining overall `ConnectTimeout` budget
- Respects context cancellation during backoff
- Permanent login failures (`kuma.ErrInvalidCredentials`, `ErrTwoFactorRequired`, `ErrInvalidTOTPCode`,
  `ErrTwoFactorLocked`, `ErrInvalidSessionToken` including `ErrUserInactive`, `ErrAuthRequired`,
  `ErrAPIKeyUnsupported`, `ErrAPIKeyRejected`, `ErrAPIKeySetupRequired`), a server certificate that
  does not match the pinned fingerprint (`kuma.ErrCertificateFingerprintMismatch`) and one that does not
  verify (`IsCertificateVerificationError`) are returned after the first
  attempt: retrying them only burns attempts against the server's login rate limit. So are a rejected
  header, API key, User-Agent, base URL or certificate fingerprint (`IsRequestConfigError`, any
  `*kuma.RequestConfigError`) and
  a refused cross-origin redirect (`IsRefusedRedirect`, any `*kuma.RedirectError`).
  `client_real_errors_test.go` pins that against the real `kuma.New`. An auth scheme probe error
  (`IsAuthSchemeProbeError`) with a 4xx status is permanent too (`IsPermanentProbeError`, a proxy
  refusing the request), except 408, 425 and 429 (a gateway asking to try again later); those, a
  5xx and a redirect within the origin (`Redirected`, or `Err` for one that cannot be followed, such
  as a loop) are retried, because they may pass
- Except a refused one-time code (`ErrInvalidTOTPCode`) from an attempt of at most
  `totpReplayAttemptTimeout` (35s): the client only waits out the 2.x replay guard (a code the server
  has already accepted) within an attempt that can cover the wait, and reports a refusal it could not
  wait out with the same sentinel as a wrong secret. `isTOTPReplayRetryable` tells the two apart by
  the attempt timeout, and the loop retries such a refusal once, after `nextTOTPStepDelay` (the next
  30s step plus a second), if the remaining budget covers it. A second refusal is permanent.
  `newClientDirectWithRetry` takes the delay function as a parameter, so tests skip that wait
- A refused session token followed by a failed password login arrives as one
  `*kuma.SessionTokenFallbackError` wrapping both, so it always matches `ErrInvalidSessionToken`.
  `PasswordFallbackCause` ([fallback.go](fallback.go)) reads its `PasswordErr` with `errors.As`,
  and `isPermanentLoginError` judges it by the password half: a timeout,
  transport failure or rate limit there is retried like any other, and `retryDelay` reads the
  `RetryAfter` of the password half
- A rate limited login (`kuma.ErrRateLimited`) waits `RetryAfter` (`*kuma.RateLimitedError`, Uptime Kuma 3.x)
  or, where the server names none (2.x, which allows 20 logins per minute), `rateLimitWindow` of 1 minute
  instead of the backoff. That wait is not capped by `maxRetryDelay`; a wait at or beyond the remaining budget
  returns the error at once, so with the default 30s `ConnectTimeout` a 2.x rate limit is never retried
- Retry decisions are unit tested through the `connectFunc` parameter of `newClientDirectWithRetry`, which
  takes `kuma.New` in production and a fake in tests

**Backoff Schedule (with defaults):**

- Attempt 1: Immediate
- Attempt 2: ~500ms (400–600ms with jitter)
- Attempt 3: ~1s (800ms–1.2s with jitter)
- Attempt 4: ~2s (1.6–2.4s with jitter)

### Acceptance Tests

During acceptance tests, the same pooled configuration is used:

```go
config := &Config{
    Endpoint: "http://localhost:3001",
    Username: "admin",
    Password: "Kuma-Test-8f4Q2xR9p",  // Same as main_test.go
    EnableConnectionPool: true,
}

client, err := client.New(ctx, config)
if err != nil {
    // Handle error
}
// Pool manages lifecycle - connection shared across all tests
```

**Pool Behavior:**

- First call creates new connection using same retry logic
- Subsequent calls return existing connection (if config matches)
- Config validation prevents credential confusion
- Reference counting tracks usage (for debugging)
- Connection persists until explicit pool closure

## Connection Pool Implementation

### Singleton Pattern

The pool uses `sync.Once` to ensure only one global pool instance exists:

```go
func GetGlobalPool() *Pool
```

**Global State:**

- `globalPool`: The singleton pool instance
- `globalPoolOnce`: Ensures single initialization
- `globalPoolMu`: Protects pool and once during reset

### Pool Operations

#### GetOrCreate

Returns existing client or creates new one:

```go
client, err := pool.GetOrCreate(ctx, config)
```

**Validation:**

- If pool has existing client, validates config matches (endpoint, credentials including TOTP
  secret and session token, auth scheme, timeouts, max retries)
- LogLevel not validated (first connection's level is used)
- Increments reference count on success
- Returns error on config mismatch to prevent credential confusion

#### Release

Decrements reference count (for debugging):

```go
pool.Release()
```

**Note:** The provider calls this from a goroutine watching the Configure RPC context, which is cancelled as soon as
`Configure` returns — long before the client stops being used. The count therefore pairs with `GetOrCreate` calls, not
with live users. `Release` performs no automatic cleanup at `refs=0`; teardown is explicit, via `CloseGlobalPool()`.
Because the release is asynchronous, a caller that closes the pool immediately after its last `Configure` may still
observe a non-zero count.

#### Close

Forcefully closes pooled connection and resets pool state:

```go
err := pool.Close()
```

**Behavior:**

- Calls `client.Disconnect()` on underlying Socket.IO connection
- Resets all pool fields to nil/zero
- Should only be called during test cleanup

### Global Pool Management

Convenience functions for test lifecycle:

```go
// Close the global pool (called in TestMain cleanup)
err := CloseGlobalPool()

// Reset for test isolation (used in individual tests if needed)
ResetGlobalPool()
```

**CloseGlobalPool Validation:**

- Delegates to `Pool.CloseIfUnused`, which checks the reference count and closes
  in one critical section so a concurrent `Release` cannot slip between them
- Returns an error if refs != 0 (indicates leak)

## Integration with Provider

### Provider Configure Method

In [../provider/provider.go](../provider/provider.go), the provider creates a client:

```go
func (p *UptimeKumaProvider) Configure(ctx context.Context, req provider.ConfigureRequest, resp *provider.ConfigureResponse) {
    // ... read config from req.Config

    // buildClientConfig maps every provider attribute, credentials included,
    // and always sets EnableConnectionPool.
    config := buildClientConfig(&data, opts)

    // connect sets OnSessionTokenRejected, calls client.New with
    // context.Background() (Terraform's context cancels too early), and warns
    // about a token the server refused and the password took over from - also
    // when the connection then failed, with the error added after it.
    kumaClient := connect(data.Endpoint.ValueString(), config, client.New, &resp.Diagnostics)
    if kumaClient == nil {
        return
    }

    // Wrapped in a *providerData, see "Resource Configure Method" below
    pd := &providerData{client: kumaClient, password: data.Password.ValueString()}
    resp.DataSourceData = pd
    resp.ResourceData = pd
}
```

**Critical Context Detail:**

- Uses `context.Background()` not Terraform's context
- Terraform cancels its context after Configure() completes
- Socket.IO connection must outlive the Configure method
- A goroutine watches the Configure RPC context and calls `Pool.Release` when it
  is cancelled. That happens as soon as Configure returns, so the reference
  count tracks Configure calls rather than live users; the connection itself
  lives until `CloseGlobalPool`

### Resource Configure Method

Resources receive the client via `ProviderData`, which carries a `*providerData`, not
the client itself. `configureClient` unwraps it, so no resource repeats the type
assertion:

```go
func (r *MonitorHTTPResource) Configure(
    _ context.Context,
    req resource.ConfigureRequest,
    resp *resource.ConfigureResponse,
) {
    r.client = configureClient(req.ProviderData, &resp.Diagnostics)
}
```

`configureClient` ([../provider/provider_data.go](../provider/provider_data.go)) returns
nil when `ProviderData` is nil, which is how the framework calls Configure before the
provider itself is configured, and raises a diagnostic on any other type.

## Testing Considerations

### Acceptance Test Setup

In [../provider/main_test.go](../provider/main_test.go):

```go
func runTests(m *testing.M) (exitcode int) {
    // ... Docker setup

    // Purge the container and close both connections however we leave.
    defer func() {
        outOfBandClient.Disconnect()
        client.CloseGlobalPool()
        pool.Purge(container)
    }()

    // The first connection runs autosetup, which creates the admin user.
    // setupKuma retries it until the server is ready. It is kept as the
    // out-of-band client for the disappears tests instead of being closed,
    // because creating another one would hit Uptime Kuma's login rate limit.
    outOfBandClient, err = setupKuma(pool, endpoint)
    // ... Error handling

    // Run tests. The provider opens the pooled connection itself, from
    // Configure. Every test shares it, except those that call
    // testAccIsolatePool.
    return m.Run()
}
```

Pooling is not switched on by the tests: the provider always passes
`EnableConnectionPool: true` to `client.New`, so a single connection is shared no
matter how many provider instances Terraform creates.

**Global Variables** (used by all tests):

```go
var (
    endpoint        string       // e.g., "http://localhost:32768"
    outOfBandClient *kuma.Client // deletes resources behind Terraform's back
)

const (
    username = "admin"
    password = "Kuma-Test-8f4Q2xR9p"  // throwaway credentials for the test container
)
```

**Why Pooling?**

- Uptime Kuma rate limits login attempts
- Without pooling, parallel acceptance tests trigger "login: Too frequently" errors
- Single shared connection prevents rate limit issues
- Reference counting helps detect leaks

### Pool Lifecycle

1. **Setup**: Initial client created for autosetup, then kept as the out-of-band client
2. **Tests Run**: The provider's `Configure` passes `EnableConnectionPool: true`
3. **First Configure**: Creates the pooled connection via `GetOrCreate()`
4. **Subsequent Configure calls**: Reuse the existing pooled connection, refs incremented
5. **Cleanup**: `CloseGlobalPool()` called, validates refs=0, disconnects

### Test Isolation

If individual tests need pool isolation:

```go
func TestSomething(t *testing.T) {
    // Reset pool state before test
    ResetGlobalPool()
    defer CloseGlobalPool()

    // Test code
}
```

## Error Handling Patterns

### Client Creation Errors

```go
client, err := client.New(ctx, config)
if err != nil {
    return fmt.Errorf("create uptime kuma client: %w", err)
}
```

**Common Errors:**

- `"endpoint is required"` - Config validation failure
- `kuma.ErrInvalidTOTPSecret` - a `TOTPSecret` that is not base32, rejected before connecting
- `"failed after 4 attempts: ..."` - Connection retry exhaustion (with default `max_retries=3`)
- `"connection cancelled: ..."` - Context cancellation during retry
- `"pool config mismatch: ..."` - Credential confusion prevention

### Pool Errors

```go
err := CloseGlobalPool()
if err != nil {
    // "failed to close global pool, expected 0 refs, got: N"
    // Indicates potential resource leak
}
```

## Dependencies

- `github.com/breml/go-uptime-kuma-client` - Uptime Kuma API client
  - Provides `kuma.Client` type and `kuma.New()` constructor
  - Socket.IO-based real-time connection
  - `WithLogLevel()` option for debugging

## Design Decisions

### Why context.Background()?

Terraform's context is cancelled immediately after Configure() completes. Socket.IO connections must outlive this method
to be usable by resources. A separate goroutine monitors for actual cleanup signals.

### Why Singleton Pool?

Acceptance tests run in a single process with multiple provider instances. A singleton ensures all providers share one
connection, preventing rate limiting.

### Why Reference Counting?

Primarily for debugging and detecting leaks. Currently not used for automatic cleanup, but provides visibility into pool
usage patterns.

### Why Not Close Connection Between Tests?

Creating/destroying connections is slow and triggers rate limiting. Keeping one connection alive across all tests is
faster and more reliable.

### Why Config Validation?

Prevents credential confusion where different tests might try to use the pool with different endpoints or credentials.
Fails fast with clear error message.

## Future Enhancements

Potential improvements (not currently implemented):

1. **Automatic Cleanup**: Use reference counting to automatically close connection when refs reach 0
2. **Multiple Pools**: Support multiple pools for different endpoints
3. **Connection Health Checks**: Verify connection is still alive before returning from pool
4. **Metrics**: Track connection attempts, failures, pool hits/misses
5. **Graceful Degradation**: Fall back to direct connection if pool fails
