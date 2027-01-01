// Package fsutil provides durable local file publication helpers.
package fsutil

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// ErrPublished reports that the rename succeeded but the parent directory sync
// failed. The new content may be visible; callers must reread before retrying.
var ErrPublished = errors.New("file published but directory sync failed")

// AtomicWrite replaces path with data: same-directory temporary file, chmod,
// write, file sync, close, rename, then directory sync. On error the caller
// must reread path before assuming the old content is still current.
func AtomicWrite(path string, data []byte, mode os.FileMode) error {
	dir := filepath.Dir(path)
	f, err := os.CreateTemp(dir, filepath.Base(path)+".tmp-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	if err := f.Chmod(mode); err != nil {
		f.Close()
		return err
	}
	if _, err := f.Write(data); err != nil {
		f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		return err
	}
	if err := syncDir(dir); err != nil {
		return fmt.Errorf("%w: %v", ErrPublished, err)
	}
	return nil
}

// AtomicCreate writes path only if it does not already exist. A failure before
// publication removes the partial file it created.
func AtomicCreate(path string, data []byte, mode os.FileMode) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
	if err != nil {
		return err
	}
	fail := func(err error) error {
		f.Close()
		os.Remove(path)
		return err
	}
	if _, err := f.Write(data); err != nil {
		return fail(err)
	}
	if err := f.Sync(); err != nil {
		return fail(err)
	}
	if err := f.Close(); err != nil {
		os.Remove(path)
		return err
	}
	return syncDir(filepath.Dir(path))
}

func syncDir(dir string) error {
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer d.Close()
	return d.Sync()
}
