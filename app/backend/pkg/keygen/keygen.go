// Package keygen makes the project's development secrets as files, with
// go-framework's security/keygen. Existing files are kept, so it is safe to
// run repeatedly.
package keygen

import (
	"io"
	"os"

	"github.com/cockroachdb/errors"
	fwkeygen "github.com/thor0155/go-framework/security/keygen"
)

// Generate creates in dir each of the project's secrets that is not there
// yet, and names each file it creates on log.
func Generate(dir string, log io.Writer) error {
	g, err := fwkeygen.NewFileGenerator(dir, fwkeygen.WithLog(log))
	if err != nil {
		return err
	}
	// 0755: the containers' non-root user must enter the mounted directory
	if err := os.Chmod(dir, 0o755); err != nil {
		return errors.WithStack(err)
	}
	// signs the employees' access tokens
	if err := g.ApplyEd25519Pair("agent-jwt"); err != nil {
		return err
	}
	return g.ApplyRandomSecret("internal.token", 32) // the services' shared token
}
