// Package infra builds the shared building blocks of the ITSM service from
// its config.
package infra

import (
	"aiagentdemo/itsm/internal/config"

	"github.com/thor0155/go-framework/security"
)

// InternalToken is what the calling services prove themselves with.
type InternalToken string

func ProvideInternalToken(cfg *config.Config) (InternalToken, error) {
	t, err := security.ReadSecretFile(cfg.InternalTokenFile)
	return InternalToken(t), err
}
