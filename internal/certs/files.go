package certs

import (
	"crypto/ecdsa"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

const (
	secretMode fs.FileMode = 0o600
	publicMode fs.FileMode = 0o644
	dirMode    fs.FileMode = 0o700

	certificateType = "CERTIFICATE"
	requestType     = "CERTIFICATE REQUEST"
)

type file struct {
	name string
	data []byte
	mode fs.FileMode
}

func certificateFile(name string, cert *x509.Certificate) file {
	return file{name: name, mode: publicMode,
		data: pem.EncodeToMemory(&pem.Block{Type: certificateType, Bytes: cert.Raw})}
}

func keyFile(name string, key *ecdsa.PrivateKey) (file, error) {
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return file{}, fmt.Errorf("encode key: %w", err)
	}
	return file{name: name, mode: secretMode,
		data: pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})}, nil
}

// writeNew writes all files into dir, or none. It never overwrites one.
func writeNew(dir string, files []file) (err error) {
	if err := os.MkdirAll(dir, dirMode); err != nil {
		return err
	}
	var written []*newFile
	defer func() {
		if err != nil {
			for _, f := range written {
				f.discard()
			}
		}
	}()
	for _, f := range files {
		n, err := createNew(filepath.Join(dir, f.name), f.mode)
		if err != nil {
			return err
		}
		written = append(written, n)
	}
	for i, f := range files {
		if err := written[i].finish(f.data); err != nil {
			return err
		}
	}
	return nil
}

// newFile is a file that this run created and may therefore remove again.
type newFile struct{ f *os.File }

func createNew(path string, mode fs.FileMode) (*newFile, error) {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode) //nolint:gosec // G304: the operator names the file to write
	if errors.Is(err, fs.ErrExist) {
		return nil, fmt.Errorf("%s already exists and is never overwritten", path)
	}
	if err != nil {
		return nil, err
	}
	return &newFile{f: f}, nil
}

func (n *newFile) finish(data []byte) error {
	_, err := n.f.Write(data)
	return errors.Join(err, n.f.Sync(), n.f.Close())
}

func (n *newFile) discard() {
	_ = n.f.Close() // already closed when a later file failed
	_ = os.Remove(n.f.Name())
}

// readPEM returns the only PEM block of a file, which must have the given type.
func readPEM(path, blockType string) ([]byte, error) {
	data, err := os.ReadFile(path) //nolint:gosec // G304: the operator names the file to read
	if err != nil {
		return nil, err
	}
	block, rest := pem.Decode(data)
	if block == nil || block.Type != blockType {
		return nil, fmt.Errorf("%s holds no %s", path, blockType)
	}
	if next, _ := pem.Decode(rest); next != nil {
		return nil, fmt.Errorf("%s holds more than one PEM block", path)
	}
	return block.Bytes, nil
}
