package justworks

import "os"

// FileTokenStore rejects Windows before these helpers run: POSIX modes cannot
// establish ACL safety. Use the OS vault or a protected custom store.
func checkFileOwner(os.FileInfo) error { return nil }
func syncDirectory(string) error       { return nil }
