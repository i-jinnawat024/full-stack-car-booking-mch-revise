package auth

import (
	"context"
	"errors"
	"strings"
	"sync"
	"time"
)

type Clock interface{ Now() time.Time }

// Organization is the part of an organisation the UI shows next to a user.
type Organization struct{ ID, Name, ShortName string }

// Account is a user as the auth layer sees them.
type Account struct {
	ID                 string
	EmployeeID         string
	FirstName          string
	LastName           string
	Org                Organization
	Role               Role
	Mobile             string
	Email              string
	IsActive           bool
	MustChangePassword bool
	CreatedAt          time.Time
	PasswordHash       string // only filled by AccountByEmployeeID / AccountByID
}

func (a Account) Name() string { return a.FirstName + " " + a.LastName }

func (a Account) Principal() Principal {
	return Principal{UserID: a.ID, Name: a.Name(), OrgID: a.Org.ID, Role: a.Role}
}

// Session is an authenticated request context.
type Session struct {
	Token     string // raw token: only present right after Login; Authenticate echoes the presented one
	IDHash    []byte
	CSRF      string
	Account   Account
	ExpiresAt time.Time
}

type NewSession struct {
	IDHash    []byte
	UserID    string
	CreatedAt time.Time
	ExpiresAt time.Time
}

type PasswordUpdate struct {
	UserID         string
	Hash           string
	MustChange     bool
	RevokeSessions bool   // delete the user's sessions…
	KeepSession    []byte // …except this one (nil = delete all)
}

// Store is implemented by internal/store (Postgres) and authtest.MemStore.
type Store interface {
	AccountByEmployeeID(ctx context.Context, employeeID string) (Account, error) // ErrNotFound
	AccountByID(ctx context.Context, id string) (Account, error)                 // ErrNotFound
	CreateSession(ctx context.Context, s NewSession) error
	// SessionAccount finds a live session: not expired, and the user is active.
	SessionAccount(ctx context.Context, idHash []byte, now time.Time) (Account, time.Time, error) // ErrNotFound
	DeleteSession(ctx context.Context, idHash []byte) error
	SetPassword(ctx context.Context, u PasswordUpdate) error
	DeleteExpiredSessions(ctx context.Context, now time.Time) (int, error)
}

type Options struct {
	SessionTTL time.Duration // default 12h (absolute lifetime; there is no sliding renewal)
	Limiter    *Limiter      // default: 10 failures per 15 minutes
}

type Service struct {
	store   Store
	hasher  PasswordHasher
	clock   Clock
	ttl     time.Duration
	limiter *Limiter

	dummyOnce sync.Once
	dummyHash string
}

func NewService(store Store, hasher PasswordHasher, clock Clock, opt Options) *Service {
	if opt.SessionTTL <= 0 {
		opt.SessionTTL = 12 * time.Hour
	}
	if opt.Limiter == nil {
		opt.Limiter = NewLimiter(10, 15*time.Minute)
	}
	return &Service{store: store, hasher: hasher, clock: clock, ttl: opt.SessionTTL, limiter: opt.Limiter}
}

type LoginInput struct {
	EmployeeID string
	Password   string
	ClientKey  string // e.g. the client IP; counted separately from the employee id
}

const maxPasswordBytes = 1024 // refuse absurd inputs before hashing

// Login checks the credentials and opens a session.
//
// Unknown and inactive accounts cost the same hashing time as a wrong password,
// and all three return ErrInvalidCredentials, so neither the message nor the
// timing tells an attacker which employee ids exist.
func (s *Service) Login(ctx context.Context, in LoginInput) (Session, error) {
	now := s.clock.Now()
	idKey := "id:" + strings.ToLower(strings.TrimSpace(in.EmployeeID))
	keys := []string{idKey}
	if in.ClientKey != "" {
		keys = append(keys, "ip:"+in.ClientKey)
	}
	if wait := s.limiter.Blocked(now, keys...); wait > 0 {
		return Session{}, &RateLimitedError{RetryAfter: wait}
	}
	fail := func() (Session, error) {
		s.limiter.Fail(now, keys...)
		return Session{}, ErrInvalidCredentials
	}
	if in.EmployeeID == "" || in.Password == "" || len(in.Password) > maxPasswordBytes {
		return fail()
	}

	acct, err := s.store.AccountByEmployeeID(ctx, strings.TrimSpace(in.EmployeeID))
	if errors.Is(err, ErrNotFound) || (err == nil && !acct.IsActive) {
		_, _, _ = s.hasher.Verify(in.Password, s.dummy()) // equalise timing
		return fail()
	}
	if err != nil {
		return Session{}, err
	}
	ok, rehash, err := s.hasher.Verify(in.Password, acct.PasswordHash)
	if err != nil {
		return Session{}, err
	}
	if !ok {
		return fail()
	}
	s.limiter.Reset(idKey)

	if rehash { // parameters were raised since this hash was made: upgrade it now
		if h, err := s.hasher.Hash(in.Password); err == nil {
			_ = s.store.SetPassword(ctx, PasswordUpdate{UserID: acct.ID, Hash: h, MustChange: acct.MustChangePassword})
		}
	}

	token, idHash, err := newToken()
	if err != nil {
		return Session{}, err
	}
	expires := now.Add(s.ttl)
	if err := s.store.CreateSession(ctx, NewSession{IDHash: idHash, UserID: acct.ID, CreatedAt: now, ExpiresAt: expires}); err != nil {
		return Session{}, err
	}
	acct.PasswordHash = ""
	return Session{Token: token, IDHash: idHash, CSRF: CSRFToken(token), Account: acct, ExpiresAt: expires}, nil
}

// Authenticate resolves a cookie value to a live session.
func (s *Service) Authenticate(ctx context.Context, token string) (Session, error) {
	if len(token) != tokenLen {
		return Session{}, ErrUnauthenticated
	}
	idHash := hashToken(token)
	acct, expires, err := s.store.SessionAccount(ctx, idHash, s.clock.Now())
	if errors.Is(err, ErrNotFound) {
		return Session{}, ErrUnauthenticated
	}
	if err != nil {
		return Session{}, err
	}
	return Session{Token: token, IDHash: idHash, CSRF: CSRFToken(token), Account: acct, ExpiresAt: expires}, nil
}

// Logout ends the session (idempotent).
func (s *Service) Logout(ctx context.Context, sess Session) error {
	return s.store.DeleteSession(ctx, sess.IDHash)
}

// ChangePassword sets a new password after verifying the current one, and ends
// every other session of the user (e.g. a stolen cookie on another device).
func (s *Service) ChangePassword(ctx context.Context, sess Session, current, next string) error {
	now := s.clock.Now()
	key := "pw:" + sess.Account.ID
	if wait := s.limiter.Blocked(now, key); wait > 0 {
		return &RateLimitedError{RetryAfter: wait}
	}
	acct, err := s.store.AccountByID(ctx, sess.Account.ID)
	if err != nil {
		return err
	}
	ok, _, err := s.hasher.Verify(current, acct.PasswordHash)
	if err != nil {
		return err
	}
	if !ok {
		s.limiter.Fail(now, key)
		return ErrWrongPassword
	}
	s.limiter.Reset(key)
	if err := ValidatePassword(next); err != nil {
		return err
	}
	if next == current {
		return ErrPasswordPolicy
	}
	h, err := s.hasher.Hash(next)
	if err != nil {
		return err
	}
	return s.store.SetPassword(ctx, PasswordUpdate{
		UserID: acct.ID, Hash: h, MustChange: false, RevokeSessions: true, KeepSession: sess.IDHash,
	})
}

// ResetPassword lets an admin set a temporary password. The user must change it
// at next login and all their sessions end. Replaces the old "forgot password by
// birth year" flow.
func (s *Service) ResetPassword(ctx context.Context, by Principal, userID, newPassword string) error {
	if by.Role != RoleAdmin {
		return ErrForbidden
	}
	if err := ValidatePassword(newPassword); err != nil {
		return err
	}
	acct, err := s.store.AccountByID(ctx, userID)
	if err != nil {
		return err
	}
	h, err := s.hasher.Hash(newPassword)
	if err != nil {
		return err
	}
	return s.store.SetPassword(ctx, PasswordUpdate{UserID: acct.ID, Hash: h, MustChange: true, RevokeSessions: true})
}

// PurgeExpired deletes expired sessions; run it periodically.
func (s *Service) PurgeExpired(ctx context.Context) (int, error) {
	return s.store.DeleteExpiredSessions(ctx, s.clock.Now())
}

func (s *Service) dummy() string {
	s.dummyOnce.Do(func() { s.dummyHash, _ = s.hasher.Hash("dummy-password-for-timing") })
	return s.dummyHash
}
