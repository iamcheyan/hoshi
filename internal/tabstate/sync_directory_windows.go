package tabstate

// Windows does not support File.Sync on a directory opened by os.Open.
// save still syncs and closes the temporary file before renaming it.
func syncDirectory(_ string) error { return nil }
