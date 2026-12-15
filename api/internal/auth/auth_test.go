package auth_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"carbooking/internal/auth"
	"carbooking/internal/auth/authtest"
)

var ctx = context.Background()

// cheap parameters: tests must not spend 64 MiB per hash
var fast = auth.Argon2id{MemoryKiB: 8, Time: 1, Threads: 1, SaltLen: 16, KeyLen: 32}

type clock struct{ t time.Time }

func (c *clock) Now() time.Time          { return c.t }
func (c *clock) Advance(d time.Duration) { c.t = c.t.Add(d) }

type countingHasher struct {
	auth.PasswordHasher
	verifies int
}

func (h *countingHasher) Verify(p, e string) (bool, bool, error) {
	h.verifies++
	return h.PasswordHasher.Verify(p, e)
}

type env struct {
	t      *testing.T
	svc    *auth.Service
	store  *authtest.MemStore
	clock  *clock
	hasher *countingHasher
}

func newEnv(t *testing.T) *env {
	t.Helper()
	h := &countingHasher{PasswordHasher: fast}
	st := authtest.NewMemStore()
	c := &clock{t: time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC)}
	e := &env{t: t, store: st, clock: c, hasher: h}
	e.svc = auth.NewService(st, h, c, auth.Options{SessionTTL: time.Hour})
	e.addUser("u1", "1001", "correct horse", auth.RoleUser, true)
	e.addUser("adm", "9000", "admin password", auth.RoleAdmin, true)
	e.addUser("off", "2002", "left company", auth.RoleUser, false)
	return e
}

func (e *env) addUser(id, emp, password string, role auth.Role, active bool) {
	h, err := fast.Hash(password)
	if err != nil {
		e.t.Fatal(err)
	}
	e.store.Add(auth.Account{
		ID: id, EmployeeID: emp, FirstName: "สมชาย", LastName: id, Role: role, IsActive: active,
		Org: auth.Organization{ID: "org1", Name: "ฝ่ายหนึ่ง", ShortName: "ฝ1"}, PasswordHash: h,
	})
}

func (e *env) login(emp, pw string) (auth.Session, error) {
	return e.svc.Login(ctx, auth.LoginInput{EmployeeID: emp, Password: pw})
}

func (e *env) mustLogin(emp, pw string) auth.Session {
	e.t.Helper()
	s, err := e.login(emp, pw)
	if err != nil {
		e.t.Fatalf("login %s: %v", emp, err)
	}
	return s
}

func is(t *testing.T, label string, got, want error) {
	t.Helper()
	if !errors.Is(got, want) {
		t.Errorf("%s: got %v, want %v", label, got, want)
	}
}

// ------------------------------------------------------------ password

func TestHashAndVerify(t *testing.T) {
	h1, _ := fast.Hash("s3cret-pass")
	h2, _ := fast.Hash("s3cret-pass")
	if h1 == h2 {
		t.Error("two hashes of the same password are identical (salt missing)")
	}
	if !strings.HasPrefix(h1, "$argon2id$v=19$m=8,t=1,p=1$") {
		t.Errorf("not a PHC argon2id string: %s", h1)
	}
	if ok, needs, err := fast.Verify("s3cret-pass", h1); !ok || needs || err != nil {
		t.Errorf("correct password: %v %v %v", ok, needs, err)
	}
	if ok, _, err := fast.Verify("s3cret-pasS", h1); ok || err != nil {
		t.Errorf("wrong password accepted: %v %v", ok, err)
	}
	if ok, _, _ := fast.Verify("", h1); ok {
		t.Error("empty password accepted")
	}
}

func TestVerifyFlagsAnyParameterChange(t *testing.T) {
	old, _ := fast.Hash("pw-123456")
	if _, needs, _ := fast.Verify("pw-123456", old); needs {
		t.Fatal("unchanged parameters flagged")
	}
	for name, mutate := range map[string]func(*auth.Argon2id){
		"time":    func(a *auth.Argon2id) { a.Time = 2 },
		"memory":  func(a *auth.Argon2id) { a.MemoryKiB = 16 },
		"threads": func(a *auth.Argon2id) { a.Threads = 2 },
		"key len": func(a *auth.Argon2id) { a.KeyLen = 64 },
	} {
		stronger := fast
		mutate(&stronger)
		ok, needs, err := stronger.Verify("pw-123456", old)
		if !ok || !needs || err != nil {
			t.Errorf("%s: ok=%v needsRehash=%v err=%v", name, ok, needs, err)
		}
	}
}

func TestVerifyRejectsMalformedHashes(t *testing.T) {
	for _, bad := range []string{
		"", "plaintext", "$argon2id$", "$bcrypt$v=19$m=8,t=1,p=1$YWJj$YWJj",
		"$argon2id$v=18$m=8,t=1,p=1$YWJj$YWJj", "$argon2id$v=19$m=0,t=1,p=1$YWJj$YWJj",
		"$argon2id$v=19$m=8,t=1,p=1$!!!$YWJj", "$argon2id$v=19$m=8,t=1,p=1$YWJj$",
		"$argon2id$v=19$m=99999999,t=1,p=1$YWJj$YWJj", // would allocate gigabytes
	} {
		if ok, _, err := fast.Verify("x", bad); ok || err == nil {
			t.Errorf("%q: ok=%v err=%v", bad, ok, err)
		}
	}
}

func TestValidatePassword(t *testing.T) {
	for _, tc := range []struct {
		pw string
		ok bool
	}{
		{"1234567", false}, {"12345678", true}, {strings.Repeat("a", 128), true}, {strings.Repeat("a", 129), false},
		{"รหัสผ่านไทย", true}, // 11 characters, more than 8 bytes-per-char issues
		{"สวัสดี", false},     // 6 characters although 18 bytes
		{"", false},
	} {
		if err := auth.ValidatePassword(tc.pw); (err == nil) != tc.ok {
			t.Errorf("%q: %v", tc.pw, err)
		}
	}
}

// ------------------------------------------------------------ limiter

func TestLimiter(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	l := auth.NewLimiter(3, 10*time.Minute)

	for i := 0; i < 2; i++ {
		l.Fail(now, "a")
	}
	if w := l.Blocked(now, "a"); w != 0 {
		t.Errorf("blocked after 2 of 3 failures: %v", w)
	}
	l.Fail(now.Add(time.Minute), "a")
	if w := l.Blocked(now.Add(time.Minute), "a"); w != 9*time.Minute {
		t.Errorf("retry-after = %v, want 9m (the oldest failure leaves the window in 9 minutes)", w)
	}
	if w := l.Blocked(now.Add(time.Minute), "b"); w != 0 {
		t.Error("other keys must be unaffected")
	}
	if w := l.Blocked(now.Add(time.Minute), "b", "a"); w == 0 {
		t.Error("any blocked key blocks the attempt")
	}
	if w := l.Blocked(now.Add(10*time.Minute), "a"); w != 0 {
		t.Errorf("still blocked after the window passed: %v", w)
	}
	l.Reset("a")
	if w := l.Blocked(now.Add(time.Minute), "a"); w != 0 {
		t.Error("reset did not clear")
	}
}

// ------------------------------------------------------------ login

func TestLoginSuccess(t *testing.T) {
	e := newEnv(t)
	s, err := e.login(" 1001 ", "correct horse") // surrounding spaces are ignored
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Token) != 43 || s.CSRF == "" || s.CSRF == s.Token || s.Account.ID != "u1" || s.Account.PasswordHash != "" {
		t.Errorf("session: %+v", s)
	}
	if !s.ExpiresAt.Equal(e.clock.t.Add(time.Hour)) {
		t.Errorf("expires %v", s.ExpiresAt)
	}
	if e.store.HasSessionKey([]byte(s.Token)) {
		t.Error("the raw token is stored; only its hash may be")
	}
	if !e.store.HasSessionKey(s.IDHash) {
		t.Error("session not stored under its hash")
	}
	if !auth.CSRFValid(s.Token, s.CSRF) || auth.CSRFValid(s.Token, "") || auth.CSRFValid(s.Token, s.CSRF+"x") || auth.CSRFValid("other", s.CSRF) {
		t.Error("CSRF validation")
	}
	if p := s.Account.Principal(); p.UserID != "u1" || p.OrgID != "org1" || p.Role != auth.RoleUser || p.Name != "สมชาย u1" {
		t.Errorf("principal %+v", p)
	}
}

func TestLoginFailuresAreIndistinguishable(t *testing.T) {
	e := newEnv(t)
	before := e.hasher.verifies
	for _, tc := range []struct{ name, emp, pw string }{
		{"wrong password", "1001", "nope nope"},
		{"unknown employee", "7777", "correct horse"},
		{"inactive employee with right password", "2002", "left company"},
		{"empty password", "1001", ""},
		{"empty employee", "", "correct horse"},
		{"absurdly long password", "1001", strings.Repeat("x", 5000)},
	} {
		_, err := e.login(tc.emp, tc.pw)
		is(t, tc.name, err, auth.ErrInvalidCredentials)
		if err != nil && err.Error() != auth.ErrInvalidCredentials.Error() {
			t.Errorf("%s: message differs: %v", tc.name, err)
		}
	}
	// wrong password, unknown id and inactive each ran exactly one hash verification
	if n := e.hasher.verifies - before; n != 3 {
		t.Errorf("%d verifications for 3 hashing cases: unknown/inactive accounts must cost the same as a wrong password", n)
	}
	if e.store.SessionCount("") != 0 {
		t.Error("a failed login created a session")
	}
}

func TestLoginRateLimit(t *testing.T) {
	e := newEnv(t)
	for i := 0; i < 10; i++ {
		is(t, "failure", func() error { _, err := e.login("1001", "wrong-wrong"); return err }(), auth.ErrInvalidCredentials)
	}
	_, err := e.login("1001", "correct horse") // right password, but locked
	var rl *auth.RateLimitedError
	if !errors.As(err, &rl) || rl.RetryAfter <= 0 || rl.RetryAfter > 15*time.Minute {
		t.Fatalf("expected a rate limit, got %v", err)
	}
	if _, err := e.login("9000", "admin password"); err != nil {
		t.Errorf("a different employee must not be locked: %v", err)
	}
	e.clock.Advance(15*time.Minute + time.Second)
	if _, err := e.login("1001", "correct horse"); err != nil {
		t.Errorf("still locked after the window: %v", err)
	}
}

func TestLoginRateLimitByClient(t *testing.T) {
	e := newEnv(t)
	for i := 0; i < 10; i++ { // one client sprays many different ids
		_, _ = e.svc.Login(ctx, auth.LoginInput{EmployeeID: "id" + string(rune('a'+i)), Password: "xxxxxxxx", ClientKey: "203.0.113.9"})
	}
	_, err := e.svc.Login(ctx, auth.LoginInput{EmployeeID: "9000", Password: "admin password", ClientKey: "203.0.113.9"})
	var rl *auth.RateLimitedError
	if !errors.As(err, &rl) {
		t.Errorf("the client should be blocked: %v", err)
	}
	if _, err := e.svc.Login(ctx, auth.LoginInput{EmployeeID: "9000", Password: "admin password", ClientKey: "198.51.100.1"}); err != nil {
		t.Errorf("another client: %v", err)
	}
}

func TestSuccessfulLoginResetsFailures(t *testing.T) {
	e := newEnv(t)
	for round := 0; round < 3; round++ { // 9 failures, a success, repeat: never locked
		for i := 0; i < 9; i++ {
			_, _ = e.login("1001", "wrong-wrong")
		}
		if _, err := e.login("1001", "correct horse"); err != nil {
			t.Fatalf("round %d: %v", round, err)
		}
	}
}

func TestLoginUpgradesWeakHash(t *testing.T) {
	e := newEnv(t)
	stronger := fast
	stronger.Time = 2
	e.svc = auth.NewService(e.store, stronger, e.clock, auth.Options{})
	before := e.store.Account("u1").PasswordHash
	e.store.Add(func() auth.Account { a := e.store.Account("u1"); a.MustChangePassword = true; return a }())

	e.mustLogin("1001", "correct horse")
	after := e.store.Account("u1")
	if after.PasswordHash == before || !strings.Contains(after.PasswordHash, "t=2") {
		t.Errorf("hash not upgraded: %s", after.PasswordHash)
	}
	if !after.MustChangePassword {
		t.Error("upgrading the hash must not clear must_change_password")
	}
	e.mustLogin("1001", "correct horse") // and the upgraded hash works
}

// ------------------------------------------------------------ sessions

func TestAuthenticate(t *testing.T) {
	e := newEnv(t)
	s := e.mustLogin("1001", "correct horse")

	got, err := e.svc.Authenticate(ctx, s.Token)
	if err != nil || got.Account.ID != "u1" || got.CSRF != s.CSRF || got.Account.PasswordHash != "" {
		t.Fatalf("authenticate: %+v %v", got, err)
	}

	calls := e.store.Calls["SessionAccount"]
	for _, bad := range []string{"", "short", strings.Repeat("A", 43), strings.Repeat("A", 44)} {
		_, err := e.svc.Authenticate(ctx, bad)
		is(t, "bad token "+bad, err, auth.ErrUnauthenticated)
	}
	if e.store.Calls["SessionAccount"]-calls != 1 { // only the well-formed 43-char guess reaches the store
		t.Error("malformed tokens must be rejected before the database")
	}

	e.clock.Advance(time.Hour) // exactly at expiry: expired
	_, err = e.svc.Authenticate(ctx, s.Token)
	is(t, "expired", err, auth.ErrUnauthenticated)
}

func TestSessionDiesWhenUserIsDeactivated(t *testing.T) {
	e := newEnv(t)
	s := e.mustLogin("1001", "correct horse")
	a := e.store.Account("u1")
	a.IsActive = false
	e.store.Add(a)
	_, err := e.svc.Authenticate(ctx, s.Token)
	is(t, "deactivated", err, auth.ErrUnauthenticated)
}

func TestLogout(t *testing.T) {
	e := newEnv(t)
	s1, s2 := e.mustLogin("1001", "correct horse"), e.mustLogin("1001", "correct horse")
	if err := e.svc.Logout(ctx, s1); err != nil {
		t.Fatal(err)
	}
	_, err := e.svc.Authenticate(ctx, s1.Token)
	is(t, "after logout", err, auth.ErrUnauthenticated)
	if _, err := e.svc.Authenticate(ctx, s2.Token); err != nil {
		t.Errorf("logging out one device ended another: %v", err)
	}
	if err := e.svc.Logout(ctx, s1); err != nil {
		t.Errorf("logout must be idempotent: %v", err)
	}
}

func TestPurgeExpired(t *testing.T) {
	e := newEnv(t)
	e.mustLogin("1001", "correct horse")
	e.clock.Advance(30 * time.Minute)
	e.mustLogin("9000", "admin password")
	e.clock.Advance(45 * time.Minute) // first is 75m old (expired), second 45m
	n, err := e.svc.PurgeExpired(ctx)
	if err != nil || n != 1 || e.store.SessionCount("") != 1 {
		t.Errorf("purged %d (%v), %d left", n, err, e.store.SessionCount(""))
	}
}

// ------------------------------------------------------------ passwords

func TestChangePassword(t *testing.T) {
	e := newEnv(t)
	here, elsewhere := e.mustLogin("1001", "correct horse"), e.mustLogin("1001", "correct horse")
	other := e.mustLogin("9000", "admin password")

	is(t, "wrong current", e.svc.ChangePassword(ctx, here, "not it not it", "brand new pass"), auth.ErrWrongPassword)
	is(t, "too short", e.svc.ChangePassword(ctx, here, "correct horse", "short"), auth.ErrPasswordPolicy)
	is(t, "same as current", e.svc.ChangePassword(ctx, here, "correct horse", "correct horse"), auth.ErrPasswordPolicy)
	if e.store.SessionCount("u1") != 2 {
		t.Fatal("failed attempts ended sessions")
	}

	if err := e.svc.ChangePassword(ctx, here, "correct horse", "brand new pass"); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.Authenticate(ctx, here.Token); err != nil {
		t.Errorf("the session that changed the password must stay: %v", err)
	}
	_, err := e.svc.Authenticate(ctx, elsewhere.Token)
	is(t, "other device", err, auth.ErrUnauthenticated)
	if _, err := e.svc.Authenticate(ctx, other.Token); err != nil {
		t.Errorf("another user's session was touched: %v", err)
	}
	_, err = e.login("1001", "correct horse")
	is(t, "old password", err, auth.ErrInvalidCredentials)
	e.mustLogin("1001", "brand new pass")
}

func TestChangePasswordClearsMustChange(t *testing.T) {
	e := newEnv(t)
	a := e.store.Account("u1")
	a.MustChangePassword = true
	e.store.Add(a)
	s := e.mustLogin("1001", "correct horse")
	if !s.Account.MustChangePassword {
		t.Fatal("flag not reported")
	}
	if err := e.svc.ChangePassword(ctx, s, "correct horse", "a better one"); err != nil {
		t.Fatal(err)
	}
	if e.store.Account("u1").MustChangePassword {
		t.Error("flag not cleared")
	}
}

func TestChangePasswordIsRateLimited(t *testing.T) {
	e := newEnv(t)
	s := e.mustLogin("1001", "correct horse")
	for i := 0; i < 10; i++ {
		_ = e.svc.ChangePassword(ctx, s, "guess guess", "brand new pass")
	}
	var rl *auth.RateLimitedError
	if err := e.svc.ChangePassword(ctx, s, "correct horse", "brand new pass"); !errors.As(err, &rl) {
		t.Errorf("a stolen session must not be able to brute-force the current password: %v", err)
	}
}

func TestResetPassword(t *testing.T) {
	e := newEnv(t)
	victim := e.mustLogin("1001", "correct horse")
	adm := e.mustLogin("9000", "admin password").Account.Principal()
	user := victim.Account.Principal()

	is(t, "non-admin", e.svc.ResetPassword(ctx, user, "adm", "temporary-pass"), auth.ErrForbidden)
	is(t, "weak", e.svc.ResetPassword(ctx, adm, "u1", "short"), auth.ErrPasswordPolicy)
	is(t, "unknown user", e.svc.ResetPassword(ctx, adm, "nobody", "temporary-pass"), auth.ErrNotFound)
	if _, err := e.svc.Authenticate(ctx, victim.Token); err != nil {
		t.Fatalf("refused resets must change nothing: %v", err)
	}

	if err := e.svc.ResetPassword(ctx, adm, "u1", "temporary-pass"); err != nil {
		t.Fatal(err)
	}
	_, err := e.svc.Authenticate(ctx, victim.Token)
	is(t, "victim's old session", err, auth.ErrUnauthenticated)
	_, err = e.login("1001", "correct horse")
	is(t, "old password", err, auth.ErrInvalidCredentials)
	s := e.mustLogin("1001", "temporary-pass")
	if !s.Account.MustChangePassword {
		t.Error("a reset password must be temporary (must_change_password)")
	}
}
