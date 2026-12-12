package running

// Held reports whether the OS will not delete the file at path because a
// program runs from it. Only Windows holds one; it lets the file be renamed,
// so the process is named by the path it started from, not the file's now.
func Held(path string) bool { return held(path) }
