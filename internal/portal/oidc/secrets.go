package oidc

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/google/uuid"
)

const maxSecretBytes = 4 << 10

// Secrets reads client secrets from <directory>/<tenant id>/<name>. The zero
// value has no directory and no secret.
type Secrets struct{ dir string }

// OpenSecrets checks that dir can be opened. An empty dir is the zero Secrets.
func OpenSecrets(dir string) (Secrets, error) {
	if dir == "" {
		return Secrets{}, nil
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return Secrets{}, fmt.Errorf("oidc: open the secrets directory: %w", err)
	}
	return Secrets{dir: dir}, root.Close()
}

var (
	errNoSecretsDir = errors.New("no secrets directory is set")
	errNoFolder     = errors.New("the tenant's folder is missing or is not a real folder")
	errNoFile       = errors.New("the file is missing or is not a regular file in the tenant's folder")
	errContent      = errors.New("the file is empty, too long or unreadable")
)

// read returns one tenant's secret. os.Root alone would follow a link from one
// tenant's folder to another's, because both are inside the directory. So the
// tenant's folder must be no link, and is then a root of its own that no name
// leads out of. A name that is no regular file is never opened: opening a named
// pipe does not return. No error holds the file's content.
func (s Secrets) read(tenant uuid.UUID, name string) (string, error) {
	if s.dir == "" {
		return "", errNoSecretsDir
	}
	root, err := os.OpenRoot(s.dir)
	if err != nil {
		return "", errNoFolder
	}
	defer func() { _ = root.Close() }()
	if info, err := root.Lstat(tenant.String()); err != nil || !info.IsDir() {
		return "", errNoFolder
	}
	own, err := root.OpenRoot(tenant.String())
	if err != nil {
		return "", errNoFolder
	}
	defer func() { _ = own.Close() }()
	if info, err := own.Stat(name); err != nil || !info.Mode().IsRegular() {
		return "", errNoFile
	}
	f, err := own.Open(name)
	if err != nil {
		return "", errNoFile
	}
	defer func() { _ = f.Close() }()
	b, err := io.ReadAll(io.LimitReader(f, maxSecretBytes+1))
	if err != nil || len(b) > maxSecretBytes {
		return "", errContent
	}
	secret := strings.TrimRight(string(b), "\r\n")
	if secret == "" {
		return "", errContent
	}
	return secret, nil
}
