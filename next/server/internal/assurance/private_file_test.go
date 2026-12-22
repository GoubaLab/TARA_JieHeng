package assurance

import (
	"errors"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func privateNow(t *testing.T, path string) bool {
	t.Helper()
	info, err := os.Lstat(path)
	if err != nil {
		t.Fatal(err)
	}
	private, err := IsPrivateFile(path, info)
	if err != nil {
		t.Fatal(err)
	}
	return private
}

func TestPrivateFilesAreCreatedPrivateAndCheckedOnThisPlatform(t *testing.T) {
	dir := t.TempDir()
	key := filepath.Join(dir, "k.key")
	if err := writePrivateFile(key, []byte("0123456789abcdef0123456789abcdef")); err != nil {
		t.Fatal(err)
	}
	if !privateNow(t, key) {
		t.Fatal("a file written private is reported as shared")
	}
	if err := writePrivateFile(key, []byte("x")); !errors.Is(err, fs.ErrExist) {
		t.Fatalf("writing over an existing private file: %v, want ErrExist", err)
	}
	shareWithEveryone(t, key)
	if privateNow(t, key) {
		t.Fatal("a file everyone can read is reported as private")
	}
	if err := restrictFile(key); err != nil {
		t.Fatal(err)
	}
	if !privateNow(t, key) {
		t.Fatal("restrictFile left the file shared")
	}
	if privateNow(t, dir) {
		t.Fatal("a directory is not a private file")
	}

	// A directory made private passes that on to what is created in it later, such as SQLite's WAL
	// and shared-memory files. (On Windows the 0600 below is ignored: only the inherited DACL counts.)
	nested := filepath.Join(dir, "new", "data")
	if err := mkdirAllPrivate(nested); err != nil {
		t.Fatal(err)
	}
	later := filepath.Join(nested, "later.db-wal")
	if err := os.WriteFile(later, []byte("x"), 0600); err != nil {
		t.Fatal(err)
	}
	if !privateNow(t, later) {
		t.Fatal("a file created in a private directory is shared")
	}
	if err := mkdirPrivate(nested); !errors.Is(err, fs.ErrExist) {
		t.Fatalf("mkdirPrivate over an existing directory: %v, want ErrExist", err)
	}
}

func TestSQLiteFileURIKeepsTheDriveOutOfTheAuthority(t *testing.T) {
	q := url.Values{"_txlock": {"immediate"}}
	if runtime.GOOS == "windows" {
		got := sqliteFileURI(`C:\Program Files\TARA #1\a%b.sqlite3`, q)
		if want := "file:///C:/Program%20Files/TARA%20%231/a%25b.sqlite3?_txlock=immediate"; got != want {
			t.Fatalf("got %s, want %s", got, want)
		}
	}
	if got := sqliteFileURI("/var/lib/tara/a.sqlite3", q); got != "file:///var/lib/tara/a.sqlite3?_txlock=immediate" {
		t.Fatalf("got %s", got)
	}
}

// The review found the server could not start on Windows, and once the URI was fixed it could
// not start a second time (the key file it had just written failed its own permission check).
func TestRepositoryStartsTwiceAtAPathThatNeedsEscaping(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a b#c%d", "assurance.sqlite3")
	for start := 1; start <= 2; start++ {
		repo, err := NewRepository(path)
		if err != nil {
			t.Fatalf("start %d: %v", start, err)
		}
		if _, err = repo.db.Exec(`CREATE TABLE IF NOT EXISTS probe(x)`); err != nil {
			t.Fatalf("start %d: %v", start, err)
		}
		if err = repo.Close(); err != nil {
			t.Fatal(err)
		}
	}
	for _, f := range []string{path, path + ".key"} {
		if !privateNow(t, f) {
			t.Fatalf("%s is shared", filepath.Base(f))
		}
	}
	shareWithEveryone(t, path+".key")
	_, err := NewRepository(path)
	if err == nil || !strings.Contains(err.Error(), "仅当前用户可读写") {
		t.Fatalf("a shared key file was accepted: %v", err)
	}
}
