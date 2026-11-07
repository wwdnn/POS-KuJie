// Package backup makes, verifies, encrypts, restores and reconciles PostgreSQL
// backups by driving pg_dump and pg_restore. It never touches the production
// database except to read it.
package backup

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

type Manifest struct {
	File          string    `json:"file"`
	SHA256        string    `json:"sha256"`
	SizeBytes     int64     `json:"size_bytes"`
	SchemaVersion int64     `json:"schema_version"`
	AppVersion    string    `json:"app_version"`
	CreatedAt     time.Time `json:"created_at"`
	Encrypted     string    `json:"encrypted_file,omitempty"`
	EncryptedSHA  string    `json:"encrypted_sha256,omitempty"`
	// Media is the tar.gz of MEDIA_DIR taken with the dump; empty when no media dir was given.
	Media          string `json:"media_file,omitempty"`
	MediaSHA       string `json:"media_sha256,omitempty"`
	MediaEncrypted string `json:"media_encrypted_file,omitempty"`
	MediaEncSHA    string `json:"media_encrypted_sha256,omitempty"`
}

// Tools locates pg_dump/pg_restore. PGBin may be empty to use PATH.
type Tools struct{ PGBin string }

func (t Tools) bin(name string) string {
	if t.PGBin != "" {
		return filepath.Join(t.PGBin, name)
	}
	return name
}

func run(ctx context.Context, name string, args ...string) (string, error) {
	var stdout, stderr strings.Builder
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("%s: %w: %s", filepath.Base(name), err, strings.TrimSpace(stderr.String()+stdout.String()))
	}
	// stdout only: rclone prints NOTICE lines on stderr and callers parse stdout.
	return stdout.String(), nil
}

func fileSHA256(path string) (string, int64, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", 0, err
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, f)
	return hex.EncodeToString(h.Sum(nil)), n, err
}

// Create dumps a consistent snapshot (pg_dump runs in one transaction) into
// dir, then proves the file is usable before the backup counts as successful:
// pg_restore must be able to list it and the manifest checksum must match a
// fresh read. A failed run removes its own partial output and leaves older
// backups untouched.
func (t Tools) Create(ctx context.Context, databaseURL, dir, appVersion string, schemaVersion int64, now time.Time) (m Manifest, err error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return m, err
	}
	name := "thekujie-" + now.UTC().Format("20060102T150405Z") + ".dump"
	path := filepath.Join(dir, name)
	defer func() {
		if err != nil {
			os.Remove(path)
			os.Remove(path + ".manifest.json")
		}
	}()
	if _, err = run(ctx, t.bin("pg_dump"), "--format=custom", "--no-owner", "--no-privileges", "--file="+path, "--dbname="+databaseURL); err != nil {
		return m, err
	}
	sum, size, err := fileSHA256(path)
	if err != nil {
		return m, err
	}
	if _, err = run(ctx, t.bin("pg_restore"), "--list", path); err != nil {
		return m, fmt.Errorf("backup unreadable: %w", err)
	}
	m = Manifest{File: name, SHA256: sum, SizeBytes: size, SchemaVersion: schemaVersion, AppVersion: appVersion, CreatedAt: now.UTC()}
	body, _ := json.MarshalIndent(m, "", "  ")
	return m, os.WriteFile(path+".manifest.json", body, 0o600)
}

// Verify rereads the dump and checks it against its manifest.
func (t Tools) Verify(ctx context.Context, dir string, m Manifest) error {
	path := filepath.Join(dir, m.File)
	sum, size, err := fileSHA256(path)
	if err != nil {
		return err
	}
	if sum != m.SHA256 || size != m.SizeBytes {
		return fmt.Errorf("checksum mismatch for %s", m.File)
	}
	if _, err = run(ctx, t.bin("pg_restore"), "--list", path); err != nil || m.Media == "" {
		return err
	}
	if sum, _, err := fileSHA256(filepath.Join(dir, m.Media)); err != nil || sum != m.MediaSHA {
		return fmt.Errorf("checksum mismatch for %s", m.Media)
	}
	return nil
}

// Encrypt writes <file>.age for one or more age public keys, for the dump and
// for the media archive when there is one. The private key never exists on
// this host, so a stolen offsite copy is unreadable.
func Encrypt(ctx context.Context, dir string, m Manifest, recipients []string) (Manifest, error) {
	if len(recipients) == 0 {
		return m, fmt.Errorf("no age recipient configured")
	}
	var err error
	if m.Encrypted, m.EncryptedSHA, err = encryptFile(ctx, filepath.Join(dir, m.File), recipients); err != nil {
		return m, err
	}
	if m.Media != "" {
		if m.MediaEncrypted, m.MediaEncSHA, err = encryptFile(ctx, filepath.Join(dir, m.Media), recipients); err != nil {
			return m, err
		}
	}
	return m, writeManifest(dir, m)
}

func encryptFile(ctx context.Context, src string, recipients []string) (name, sum string, err error) {
	dst := src + ".age"
	args := []string{"--output", dst}
	for _, r := range recipients {
		args = append(args, "--recipient", r)
	}
	if _, err := run(ctx, "age", append(args, src)...); err != nil {
		os.Remove(dst)
		return "", "", err
	}
	sum, _, err = fileSHA256(dst)
	return filepath.Base(dst), sum, err
}

func writeManifest(dir string, m Manifest) error {
	body, _ := json.MarshalIndent(m, "", "  ")
	return os.WriteFile(filepath.Join(dir, m.File+".manifest.json"), body, 0o600)
}

// Offsite copies the encrypted files with rclone and succeeds only when the
// remote reports the same SHA-256 as the local file.
func Offsite(ctx context.Context, dir string, m Manifest, remote string) error {
	if m.Encrypted == "" {
		return fmt.Errorf("refusing to send an unencrypted backup offsite")
	}
	files := map[string]string{m.Encrypted: m.EncryptedSHA}
	if m.MediaEncrypted != "" {
		files[m.MediaEncrypted] = m.MediaEncSHA
	}
	for name, want := range files {
		target := strings.TrimRight(remote, "/") + "/" + name
		if _, err := run(ctx, "rclone", "copyto", filepath.Join(dir, name), target); err != nil {
			return err
		}
		out, err := run(ctx, "rclone", "hashsum", "sha256", target)
		if err != nil {
			return err
		}
		if f := strings.Fields(out); len(f) == 0 || f[0] != want {
			return fmt.Errorf("offsite checksum mismatch for %s", name)
		}
	}
	return nil
}

// Prune removes local backups older than keepDays, but never the newest one,
// so a broken nightly job cannot empty the directory.
func Prune(dir string, keepDays int, now time.Time) (removed []string, err error) {
	files, err := filepath.Glob(filepath.Join(dir, "thekujie-*.manifest.json"))
	if err != nil {
		return nil, err
	}
	var ms []Manifest
	for _, f := range files {
		body, err := os.ReadFile(f)
		if err != nil {
			return nil, err
		}
		var m Manifest
		if json.Unmarshal(body, &m) == nil && m.File != "" {
			ms = append(ms, m)
		}
	}
	sort.Slice(ms, func(i, j int) bool { return ms[i].CreatedAt.After(ms[j].CreatedAt) })
	cutoff := now.AddDate(0, 0, -keepDays)
	for i, m := range ms {
		if i == 0 || m.CreatedAt.After(cutoff) {
			continue
		}
		for _, name := range []string{m.File, m.File + ".age", m.Media, m.Media + ".age", m.File + ".manifest.json"} {
			if name == "" || name == ".age" {
				continue // no media archive: Join(dir, "") would be dir itself
			}
			if e := os.Remove(filepath.Join(dir, name)); e == nil {
				removed = append(removed, name)
			}
		}
	}
	return removed, nil
}

// Load reads the manifest next to a dump.
func Load(dumpPath string) (Manifest, error) {
	var m Manifest
	body, err := os.ReadFile(dumpPath + ".manifest.json")
	if err != nil {
		return m, err
	}
	return m, json.Unmarshal(body, &m)
}
