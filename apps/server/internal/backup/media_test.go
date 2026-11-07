package backup

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestMediaArchiveRoundTripAndGuards(t *testing.T) {
	media, dir, restored := t.TempDir(), t.TempDir(), filepath.Join(t.TempDir(), "restored")
	for name, body := range map[string]string{"ab/abc/thumb.jpg": "t", "ab/abc/card.jpg": "cc", "zz/zzz/card.jpg": "z"} {
		p := filepath.Join(media, name)
		os.MkdirAll(filepath.Dir(p), 0o700)
		os.WriteFile(p, []byte(body), 0o600)
	}
	m := Manifest{File: "thekujie-x.dump"}
	m, err := Media(dir, m, media)
	if err != nil || m.Media == "" || m.MediaSHA == "" {
		t.Fatalf("media archive: %+v %v", m, err)
	}
	if err := RestoreMedia(dir, m, restored); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{"ab/abc/thumb.jpg": "t", "ab/abc/card.jpg": "cc", "zz/zzz/card.jpg": "z"} {
		if got, _ := os.ReadFile(filepath.Join(restored, name)); string(got) != want {
			t.Fatalf("%s = %q", name, got)
		}
	}
	if err := RestoreMedia(dir, m, restored); err == nil {
		t.Fatal("restore over non-empty media dir accepted")
	}
	// Corrupt archive must be refused before anything is unpacked.
	os.WriteFile(filepath.Join(dir, m.Media), []byte("junk"), 0o600)
	if err := RestoreMedia(dir, m, filepath.Join(t.TempDir(), "x")); err == nil {
		t.Fatal("corrupt archive accepted")
	}
	// No media dir: manifest unchanged.
	none, err := Media(dir, Manifest{File: "a.dump"}, filepath.Join(dir, "missing"))
	if err != nil || none.Media != "" {
		t.Fatalf("missing dir: %+v %v", none, err)
	}
}

func TestPruneRemovesMediaArchiveAndSurvivesNone(t *testing.T) {
	dir := t.TempDir()
	now := time.Now()
	for i, media := range []string{"", "thekujie-old.dump.media.tar.gz", ""} {
		name := []string{"thekujie-new.dump", "thekujie-old.dump", "thekujie-older.dump"}[i]
		at := now.AddDate(0, 0, -[]int{0, 40, 50}[i])
		os.WriteFile(filepath.Join(dir, name), []byte("x"), 0o600)
		if media != "" {
			os.WriteFile(filepath.Join(dir, media), []byte("x"), 0o600)
		}
		os.WriteFile(filepath.Join(dir, name+".manifest.json"), []byte(`{"file":"`+name+`","media_file":"`+media+`","created_at":"`+at.Format(time.RFC3339)+`"}`), 0o600)
	}
	if _, err := Prune(dir, 30, now); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "thekujie-old.dump.media.tar.gz")); err == nil {
		t.Fatal("old media archive kept")
	}
	if _, err := os.Stat(dir); err != nil {
		t.Fatal("backup dir itself was removed")
	}
	if _, err := os.Stat(filepath.Join(dir, "thekujie-new.dump")); err != nil {
		t.Fatal("newest backup removed")
	}
}
