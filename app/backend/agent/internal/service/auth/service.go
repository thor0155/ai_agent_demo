// Package auth signs employees in and out.
package auth

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"strconv"
	"strings"
	"time"

	"aiagentdemo/agent/internal/dao/accountd"
	"aiagentdemo/agent/internal/model"
	"aiagentdemo/pkg/apierr"

	"github.com/thor0155/go-framework/authx"
	"github.com/thor0155/go-framework/db/postgres"
	"github.com/thor0155/go-framework/httpx"
	"github.com/thor0155/go-framework/security"
)

// emailLimit slows down guessing one account's password from many addresses.
var emailLimit = httpx.Limit{Max: 10, Window: time.Minute}

type Service struct {
	db       postgres.DB
	accounts accountd.AccountDao
	issuer   *authx.Issuer
	versions authx.TokenVersionStore
	limiter  *httpx.RateLimiter
}

func NewService(db postgres.DB, accounts accountd.AccountDao, issuer *authx.Issuer,
	versions authx.TokenVersionStore, limiter *httpx.RateLimiter) *Service {
	return &Service{db: db, accounts: accounts, issuer: issuer, versions: versions, limiter: limiter}
}

// Login checks the password and issues an access token. An unknown email and
// a wrong password answer the same, in the same time.
func (s *Service) Login(ctx context.Context, email, password string) (*model.Session, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	sum := sha256.Sum256([]byte(email)) // no addresses in Redis keys
	if err := s.limiter.Allow(ctx, "login-email", hex.EncodeToString(sum[:]), emailLimit); err != nil {
		return nil, err
	}
	a, err := s.accounts.FindByEmail(s.db.Session().WithContext(ctx), email)
	if err != nil {
		return nil, err
	}
	if a == nil {
		security.BurnPasswordCheck(password)
		return nil, apierr.InvalidCredentialsError
	}
	ok, err := security.VerifyPassword(a.PasswordHash, password)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, apierr.InvalidCredentialsError
	}
	subject := strconv.FormatUint(a.ID, 10)
	// never lowers it: a logout meanwhile still revokes this token
	if err := s.versions.SetVersion(ctx, subject, a.TokenVersion); err != nil {
		return nil, err
	}
	token, expiresAt, err := s.issuer.Issue(subject, a.TokenVersion)
	if err != nil {
		return nil, err
	}
	return &model.Session{AccessToken: token, ExpiresAt: expiresAt}, nil
}

// Logout revokes every token of the account.
func (s *Service) Logout(ctx context.Context, accountID uint64) error {
	version, err := s.accounts.BumpTokenVersion(s.db.Session().WithContext(ctx), accountID)
	if err != nil {
		return err
	}
	return s.versions.SetVersion(ctx, strconv.FormatUint(accountID, 10), version)
}
