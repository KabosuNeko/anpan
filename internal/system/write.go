package system

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

// writeFile replaces the file at path as a whole, so a crash or a full disk
// leaves the old content. It keeps the owner and permissions of the file, and a link stays a link.
func writeFile(path string, data []byte) error {
	target, err := filepath.EvalSymlinks(path)
	if err != nil {
		if _, err := os.Readlink(path); err == nil { // a link to a file that does not exist yet
			return os.WriteFile(path, data, 0o644)
		}
		target = path
	}

	mode := fs.FileMode(0o644)
	var info fs.FileInfo
	old, err := os.OpenFile(target, os.O_WRONLY, 0) // a read-only file must stay as it is
	if err == nil {
		fi, statErr := old.Stat()
		old.Close()
		if statErr != nil {
			return statErr
		}
		mode = fi.Mode().Perm()
		info = fi
	} else if !os.IsNotExist(err) {
		return err
	}

	tmp := tempName(target)
	_ = os.Remove(tmp) // left by a crash, or a planted link
	f, tmpErr := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_EXCL, mode)
	if os.IsPermission(tmpErr) && err == nil { // only the file itself may be written
		return os.WriteFile(target, data, mode)
	}
	if tmpErr != nil {
		return tmpErr
	}
	defer os.Remove(tmp)
	if info != nil && !copyOwner(f, info) {
		f.Close()
		return os.WriteFile(target, data, mode)
	}
	_, writeErr := f.Write(data)
	if writeErr == nil && err == nil {
		writeErr = f.Chmod(mode) // the umask may have taken bits away
	}
	if writeErr == nil {
		writeErr = f.Sync()
	}
	if closeErr := f.Close(); writeErr == nil {
		writeErr = closeErr
	}
	if writeErr != nil {
		return writeErr
	}
	if os.Rename(tmp, target) != nil {
		// Windows refuses while another program has the file open, and a
		// file mounted into a container cannot be replaced.
		return os.WriteFile(target, data, mode)
	}
	return nil
}

func tempName(path string) string {
	return fmt.Sprintf("%s.%d.tmp", path, os.Getpid())
}
