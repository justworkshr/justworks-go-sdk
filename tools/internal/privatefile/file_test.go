package privatefile

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestWriteFileRestrictsNewAndExistingFiles(t *testing.T) {
	for _, existing := range []bool{false, true} {
		path := filepath.Join(t.TempDir(), "artifact.json")
		if existing {
			if err := os.WriteFile(path, []byte("old longer artifact"), 0600); err != nil {
				t.Fatal(err)
			}
			if err := os.Chmod(path, 0644); err != nil {
				t.Fatal(err)
			}
		}
		if err := WriteFile(path, []byte("new")); err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(path)
		if err != nil || string(data) != "new" {
			t.Fatalf("artifact content: %q, %v", data, err)
		}
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		// Windows permissions use ACLs, rather than Unix group/other mode bits.
		if runtime.GOOS != "windows" && info.Mode().Perm() != 0600 {
			t.Fatalf("mode = %o", info.Mode().Perm())
		}
	}
}
