package certs

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"time"
)

// LogFile is where issued.log lines go. Sync returns once the line is on disk.
type LogFile interface {
	io.Writer
	Sync() error
	Close() error
}

// authorityLine is the first line of issued.log.
type authorityLine struct {
	Time      time.Time `json:"time"`
	Serial    string    `json:"serial"`
	Authority string    `json:"authority"`
	Expires   time.Time `json:"expires"`
	Holders   []string  `json:"holders"`
}

// issuedLine is every later line: one signed certificate.
type issuedLine struct {
	Time    time.Time `json:"time"`
	Serial  string    `json:"serial"`
	Name    string    `json:"name"`
	Expires time.Time `json:"expires"`
	By      string    `json:"by"`
}

func logLine(v any) ([]byte, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return nil, fmt.Errorf("encode log line: %w", err)
	}
	return append(b, '\n'), nil
}

// OpenLog opens an existing issued.log for appending. It doesn't create one: a
// CA folder without its log is incomplete, and signing there would hide that.
func OpenLog(path string) (LogFile, error) {
	f, err := os.OpenFile(path, os.O_RDWR|os.O_APPEND, secretMode) //nolint:gosec // G304: issued.log in the CA folder that the operator names
	if err != nil {
		return nil, err
	}
	if err := endLastLine(f); err != nil {
		return nil, errors.Join(err, f.Close())
	}
	return f, nil
}

// checkLog refuses a log whose first line isn't about the CA with this serial
// number. An emptied or foreign log would hide who holds the key and what was
// signed.
func checkLog(path, serial string) (err error) {
	f, err := os.Open(path) //nolint:gosec // G304: issued.log in the CA folder that the operator names
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, f.Close()) }()
	first, err := bufio.NewReader(f).ReadBytes('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return err
	}
	var line authorityLine
	if json.Unmarshal(first, &line) != nil || line.Serial != serial {
		return errors.New("its first line isn't about this CA: restore the file")
	}
	return nil
}

// endLastLine closes a line that a full disk or a crash cut short, so that the
// next one is still a line of its own.
func endLastLine(f *os.File) error {
	size, err := f.Seek(0, io.SeekEnd)
	if err != nil || size == 0 {
		return err
	}
	last := make([]byte, 1)
	if _, err := f.ReadAt(last, size-1); err != nil {
		return err
	}
	if last[0] == '\n' {
		return nil
	}
	_, err = f.WriteString("\n")
	return err
}

func appendLine(open func(string) (LogFile, error), path string, line issuedLine) error {
	b, err := logLine(line)
	if err != nil {
		return err
	}
	f, err := open(path)
	if err != nil {
		return err
	}
	if _, err := f.Write(b); err != nil {
		return errors.Join(err, f.Close())
	}
	return errors.Join(f.Sync(), f.Close())
}
