//nolint:testpackage // Exercise the simulated filesystem response without exporting the helper.
package rename

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func TestFinalizeCaseRename(t *testing.T) {
	for _, tt := range []struct {
		rename    func(string, string) error
		name      string
		wantError bool
	}{
		{name: "successful final rename", rename: os.Rename},
		{name: "filesystem acknowledges but leaves the temporary file", rename: func(_, _ string) error { return nil }, wantError: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			intermediate := filepath.Join(dir, "temporary")
			final := filepath.Join(dir, "Foo")

			if err := os.WriteFile(intermediate, []byte("keep me"), 0o600); err != nil {
				t.Fatal(err)
			}

			err := finalizeCaseRename(intermediate, final, tt.rename)
			if tt.wantError {
				if err == nil || !strings.Contains(err.Error(), strconv.Quote(intermediate)) {
					t.Fatalf("expected a recovery error naming %q; got %v", intermediate, err)
				}

				final = intermediate
			} else if err != nil {
				t.Fatal(err)
			}

			contents, err := os.ReadFile(final)
			if err != nil || string(contents) != "keep me" {
				t.Fatalf("expected original data at %q: %q, %v", final, contents, err)
			}
		})
	}
}
