package store

import (
	"errors"
	"testing"
	"time"

	"carbooking/internal/auth"
)

var fastHasher = auth.Argon2id{MemoryKiB: 8, Time: 1, Threads: 1, SaltLen: 16, KeyLen: 32}

// The auth.Service tests already cover the rules against an in-memory store;
// these run the same service against Postgres to prove the SQL does the same.
func TestAuthAgainstRealDatabase(t *testing.T) {
	f := setup(t)
	svc := auth.NewService(f.store, fastHasher, clockFunc(time.Now), auth.Options{SessionTTL: time.Hour})

	hash, _ := fastHasher.Hash("correct horse")
	if _, err := f.pool.Exec(ctx, `UPDATE users SET password_hash = $2, must_change_password = true WHERE id = $1::uuid`, f.user.UserID, hash); err != nil {
		t.Fatal(err)
	}
	if _, err := f.pool.Exec(ctx, `UPDATE users SET password_hash = $2 WHERE id = $1::uuid`, f.admin.UserID, hash); err != nil {
		t.Fatal(err)
	}

	s, err := svc.Login(ctx, auth.LoginInput{EmployeeID: "e1", Password: "correct horse"})
	if err != nil {
		t.Fatal(err)
	}
	a := s.Account
	if a.ID != f.user.UserID || a.Org.Name != "ฝ่ายหนึ่ง" || a.Org.ShortName != "ฝ1" || a.Role != auth.RoleUser ||
		a.Mobile != "0812345678" || !a.MustChangePassword || a.CreatedAt.IsZero() || a.PasswordHash != "" {
		t.Errorf("account: %+v", a)
	}
	if n := f.count(t, `SELECT count(*) FROM sessions WHERE id_hash = $1`, s.IDHash); n != 1 {
		t.Error("session not stored under the token hash")
	}
	if n := f.count(t, `SELECT count(*) FROM sessions WHERE id_hash = $1`, []byte(s.Token)); n != 0 {
		t.Error("raw token stored")
	}

	got, err := svc.Authenticate(ctx, s.Token)
	if err != nil || got.Account.ID != a.ID || got.CSRF != s.CSRF {
		t.Fatalf("authenticate: %+v %v", got, err)
	}

	// wrong password / unknown / inactive all look the same
	for _, emp := range []string{"e1", "nobody"} {
		_, err := svc.Login(ctx, auth.LoginInput{EmployeeID: emp, Password: "wrong-wrong"})
		wantAuthErr(t, emp, err, auth.ErrInvalidCredentials)
	}
	if _, err := f.pool.Exec(ctx, `UPDATE users SET is_active = false WHERE id = $1::uuid`, f.driver.UserID); err != nil {
		t.Fatal(err)
	}
	_, err = svc.Login(ctx, auth.LoginInput{EmployeeID: "e5", Password: "anything"})
	wantAuthErr(t, "inactive", err, auth.ErrInvalidCredentials)

	// change password: keeps this session, ends the other one
	other, _ := svc.Login(ctx, auth.LoginInput{EmployeeID: "e1", Password: "correct horse"})
	if err := svc.ChangePassword(ctx, s, "correct horse", "a brand new one"); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Authenticate(ctx, s.Token); err != nil {
		t.Errorf("own session ended: %v", err)
	}
	_, err = svc.Authenticate(ctx, other.Token)
	wantAuthErr(t, "other session", err, auth.ErrUnauthenticated)
	if f.count(t, `SELECT count(*) FROM users WHERE id = $1::uuid AND must_change_password`, f.user.UserID) != 0 {
		t.Error("must_change_password not cleared")
	}

	// admin reset ends every session of the target, and re-arms must_change
	adm, _ := svc.Login(ctx, auth.LoginInput{EmployeeID: "e4", Password: "correct horse"})
	if err := svc.ResetPassword(ctx, adm.Account.Principal(), f.user.UserID, "temporary-pass"); err != nil {
		t.Fatal(err)
	}
	_, err = svc.Authenticate(ctx, s.Token)
	wantAuthErr(t, "victim after reset", err, auth.ErrUnauthenticated)
	if _, err := svc.Authenticate(ctx, adm.Token); err != nil {
		t.Errorf("admin's own session ended: %v", err)
	}
	if f.count(t, `SELECT count(*) FROM users WHERE id = $1::uuid AND must_change_password`, f.user.UserID) != 1 {
		t.Error("must_change_password not set by reset")
	}
	wantAuthErr(t, "unknown user", svc.ResetPassword(ctx, adm.Account.Principal(), "00000000-0000-0000-0000-000000000000", "temporary-pass"), auth.ErrNotFound)
	wantAuthErr(t, "malformed user id", svc.ResetPassword(ctx, adm.Account.Principal(), "nope", "temporary-pass"), auth.ErrNotFound)

	// logout, expiry, deactivation, purge
	if err := svc.Logout(ctx, adm); err != nil {
		t.Fatal(err)
	}
	_, err = svc.Authenticate(ctx, adm.Token)
	wantAuthErr(t, "after logout", err, auth.ErrUnauthenticated)

	live, _ := svc.Login(ctx, auth.LoginInput{EmployeeID: "e4", Password: "correct horse"})
	if _, err := f.pool.Exec(ctx, `UPDATE users SET is_active = false WHERE id = $1::uuid`, f.admin.UserID); err != nil {
		t.Fatal(err)
	}
	_, err = svc.Authenticate(ctx, live.Token)
	wantAuthErr(t, "deactivated user", err, auth.ErrUnauthenticated)

	future := auth.NewService(f.store, fastHasher, clockFunc(func() time.Time { return time.Now().Add(2 * time.Hour) }), auth.Options{})
	if _, err := f.pool.Exec(ctx, `UPDATE users SET is_active = true WHERE id = $1::uuid`, f.admin.UserID); err != nil {
		t.Fatal(err)
	}
	_, err = future.Authenticate(ctx, live.Token)
	wantAuthErr(t, "expired", err, auth.ErrUnauthenticated)
	n, err := future.PurgeExpired(ctx)
	if err != nil || n < 1 || f.count(t, `SELECT count(*) FROM sessions WHERE expires_at <= now() + interval '2 hours'`) != 0 {
		t.Errorf("purged %d, err %v", n, err)
	}
}

type clockFunc func() time.Time

func (c clockFunc) Now() time.Time { return c() }

func wantAuthErr(t *testing.T, label string, got, want error) {
	t.Helper()
	if !errors.Is(got, want) {
		t.Errorf("%s: got %v, want %v", label, got, want)
	}
}

func TestCreateUser(t *testing.T) {
	f := setup(t)
	hash, _ := fastHasher.Hash("first password")
	nu := NewUser{EmployeeID: "5001", PasswordHash: hash, FirstName: "แอดมิน", LastName: "คนแรก",
		OrgName: "ฝ่ายใหม่", OrgShortName: "ฝน", Role: auth.RoleAdmin, Mobile: "0899999999", MustChange: true}

	id, err := f.store.CreateUser(ctx, nu)
	if err != nil || id == "" {
		t.Fatalf("create: %v", err)
	}
	svc := auth.NewService(f.store, fastHasher, clockFunc(time.Now), auth.Options{})
	s, err := svc.Login(ctx, auth.LoginInput{EmployeeID: "5001", Password: "first password"})
	if err != nil {
		t.Fatalf("login as the new user: %v", err)
	}
	if s.Account.Org.Name != "ฝ่ายใหม่" || s.Account.Org.ShortName != "ฝน" || s.Account.Role != auth.RoleAdmin ||
		!s.Account.MustChangePassword || s.Account.Email != "" {
		t.Errorf("account: %+v", s.Account)
	}

	// a second user in the same organisation reuses it
	nu.EmployeeID, nu.OrgShortName = "5002", "ignored"
	if _, err := f.store.CreateUser(ctx, nu); err != nil {
		t.Fatal(err)
	}
	if n := f.count(t, `SELECT count(*) FROM organizations WHERE name = 'ฝ่ายใหม่'`); n != 1 {
		t.Errorf("%d organisations named ฝ่ายใหม่", n)
	}
	if n := f.count(t, `SELECT count(*) FROM organizations WHERE short_name = 'ignored'`); n != 0 {
		t.Error("an existing organisation's short name was overwritten")
	}

	nu.EmployeeID = "5001"
	_, err = f.store.CreateUser(ctx, nu)
	wantAuthErr(t, "duplicate employee id", err, ErrEmployeeIDTaken)
}
