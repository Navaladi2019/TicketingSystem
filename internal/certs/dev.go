package certs

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
)

// devAuthority is one server CA of the development set and what it signs.
type devAuthority struct {
	pod     string
	caFile  string
	servers []devServer
}

type devServer struct {
	file string // <file>.pem and <file>.key
	name string
}

func devAuthorities() []devAuthority {
	return []devAuthority{
		{pod: "pod1", caFile: "pod1-server-ca.pem", servers: []devServer{
			{"postgres", "pg.pod1.dev.internal"},
			{"pgbouncer", "pgbouncer.pod1.dev.internal"},
		}},
		{pod: "shared", caFile: "shared-server-ca.pem", servers: []devServer{
			{"keycloak", "keycloak.shared.dev.internal"},
			{"shared-postgres", "pg.shared.dev.internal"},
		}},
	}
}

// Dev writes the server certificates for a developer machine or CI. The CA
// keys exist only in memory. With force it replaces the files of an earlier run.
func (i *Issuer) Dev(dir string, force bool) error {
	var files []file
	for _, d := range devAuthorities() {
		issued, err := i.devFiles(d)
		if err != nil {
			return err
		}
		files = append(files, issued...)
	}
	if force {
		for _, f := range files {
			if err := os.Remove(filepath.Join(dir, f.name)); err != nil && !errors.Is(err, fs.ErrNotExist) {
				return err
			}
		}
	}
	return writeNew(dir, files)
}

func (i *Issuer) devFiles(d devAuthority) ([]file, error) {
	now := i.now()
	ca, err := newAuthority(scope{kind: KindServer, environment: "dev", pod: d.pod}, now)
	if err != nil {
		return nil, err
	}
	files := []file{certificateFile(d.caFile, ca.cert)}
	for _, server := range d.servers {
		key, err := newKey()
		if err != nil {
			return nil, err
		}
		tmpl, err := leafTemplate(ca.scope, server.name, now)
		if err != nil {
			return nil, err
		}
		cert, err := ca.sign(tmpl, &key.PublicKey)
		if err != nil {
			return nil, err
		}
		private, err := keyFile(server.file+".key", key)
		if err != nil {
			return nil, err
		}
		files = append(files, certificateFile(server.file+".pem", cert), private)
	}
	return files, nil
}
