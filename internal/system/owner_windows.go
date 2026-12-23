package system

import "os"

// copyOwner has nothing to do on Windows: a new file there belongs to the user.
func copyOwner(*os.File, os.FileInfo) bool { return true }
