package backup

import (
	"archive/tar"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// Media archives mediaDir next to the dump as <dump>.media.tar.gz and records
// it in the manifest. Photos are written once and never edited, so a walk is a
// consistent copy; a file the hourly GC removes mid-walk is simply skipped.
// An empty or missing mediaDir leaves the manifest untouched.
func Media(dir string, m Manifest, mediaDir string) (Manifest, error) {
	if _, err := os.Stat(mediaDir); mediaDir == "" || errors.Is(err, fs.ErrNotExist) {
		return m, nil
	}
	name := m.File + ".media.tar.gz"
	path := filepath.Join(dir, name)
	if err := writeTarGz(path, mediaDir); err != nil {
		os.Remove(path)
		return m, err
	}
	sum, _, err := fileSHA256(path)
	if err != nil {
		return m, err
	}
	m.Media, m.MediaSHA = name, sum
	return m, writeManifest(dir, m)
}

func writeTarGz(path, root string) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	gz := gzip.NewWriter(f)
	tw := tar.NewWriter(gz)
	walkErr := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				return nil
			}
			return err
		}
		rel, _ := filepath.Rel(root, p)
		if rel == "." || !(d.IsDir() || d.Type().IsRegular()) {
			return nil
		}
		info, err := d.Info()
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		} else if err != nil {
			return err
		}
		hdr, _ := tar.FileInfoHeader(info, "")
		hdr.Name = filepath.ToSlash(rel)
		if d.IsDir() {
			hdr.Name += "/"
		}
		if err := tw.WriteHeader(hdr); err != nil || d.IsDir() {
			return err
		}
		src, err := os.Open(p)
		if errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("media file vanished while archiving: %s", rel)
		} else if err != nil {
			return err
		}
		defer src.Close()
		_, err = io.Copy(tw, src)
		return err
	})
	for _, c := range []io.Closer{tw, gz, f} {
		if err := c.Close(); walkErr == nil {
			walkErr = err
		}
	}
	return walkErr
}

// RestoreMedia verifies the archive checksum and unpacks it into target, which
// must be empty or absent so a restore can never overwrite live photos.
func RestoreMedia(dir string, m Manifest, target string) error {
	if m.Media == "" {
		return nil
	}
	path := filepath.Join(dir, m.Media)
	if sum, _, err := fileSHA256(path); err != nil {
		return err
	} else if sum != m.MediaSHA {
		return fmt.Errorf("checksum mismatch for %s", m.Media)
	}
	if entries, err := os.ReadDir(target); err == nil && len(entries) > 0 {
		return fmt.Errorf("media target %s is not empty", target)
	}
	if err := os.MkdirAll(target, 0o700); err != nil {
		return err
	}
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	tr := tar.NewReader(gz)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			return nil
		} else if err != nil {
			return err
		}
		dst := filepath.Join(target, filepath.FromSlash(hdr.Name))
		if !strings.HasPrefix(dst, filepath.Clean(target)+string(filepath.Separator)) {
			return fmt.Errorf("unsafe path in media archive: %s", hdr.Name)
		}
		if hdr.Typeflag == tar.TypeDir {
			if err := os.MkdirAll(dst, 0o700); err != nil {
				return err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
			return err
		}
		out, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err != nil {
			return err
		}
		_, err = io.Copy(out, tr)
		if cerr := out.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			return err
		}
	}
}
