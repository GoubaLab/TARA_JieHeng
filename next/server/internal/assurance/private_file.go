package assurance

import (
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

// Files holding the database, credential keys or passwords must be usable only by the account
// that runs the server. On Unix that is mode 0600 (directories 0700). On Windows Go's mode bits
// do not describe access (any writable file reports 0666), so these files get a protected DACL
// that grants only the current user, SYSTEM and Administrators, and checks read the DACL back.
// The platform halves are private_file_unix.go and private_file_windows.go.

// IsPrivateFile reports whether path, already Lstat-ed as info, is a regular file that only
// its owner (and, on Windows, SYSTEM and Administrators) can read or change.
func IsPrivateFile(path string, info fs.FileInfo) (bool, error) {
	if !info.Mode().IsRegular() {
		return false, nil
	}
	return ownerOnly(path, info)
}

// writePrivateFile creates path, which must not exist, private from the start, and writes data
// to it durably.
func writePrivateFile(path string, data []byte) error {
	f, err := createPrivateFile(path)
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	if err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	return err
}

// mkdirAllPrivate creates dir and any missing parents. A directory it creates is private, so the
// files SQLite later makes in it (WAL, shared memory, VACUUM INTO targets) are private too. An
// existing directory is left as it is, as os.MkdirAll does.
func mkdirAllPrivate(dir string) error {
	if _, err := os.Stat(dir); err == nil {
		return nil
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	return restrictDir(dir)
}

// mkdirPrivate creates dir, which must not exist, private.
func mkdirPrivate(dir string) error {
	if err := os.Mkdir(dir, 0700); err != nil {
		return err
	}
	if err := restrictDir(dir); err != nil {
		os.Remove(dir)
		return err
	}
	return nil
}

// sqliteFileURI builds the file: URI SQLite opens for an absolute path. Windows paths need a
// leading slash and forward slashes (file:///C:/data/x.db); written as-is, the drive letter is
// read as the URI authority and SQLite refuses to open the database.
func sqliteFileURI(abs string, q url.Values) string {
	p := filepath.ToSlash(abs)
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	u := url.URL{Scheme: "file", Path: p, RawQuery: q.Encode()}
	return u.String()
}
