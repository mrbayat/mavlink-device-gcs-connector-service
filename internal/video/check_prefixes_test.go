package video

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// installer/install.ps1 classifies `video --check` by these line prefixes:
// "FAIL token" and "FAIL whep reachability" keep the install and report
// NOT VERIFIED, any other "FAIL " is fatal. Renaming them here must break a
// test instead of silently changing what the installer does.
func TestCheckFailurePrefixesUsedByInstaller(t *testing.T) {
	raw, err := os.ReadFile("run.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		`"FAIL config: %v\n"`,
		`"FAIL resolve output: %v\n"`,
		`"FAIL whep client: %v\n"`,
		`"FAIL whep request: %v\n"`,
		`"FAIL whep reachability: %v\n"`,
		`"FAIL token read HTTP 403 (denied)\n"`,
		`"FAIL token read HTTP 503 (unavailable)\n"`,
		`"FAIL token read: %v\n"`,
		`"CHECK: PASS\n"`,
	} {
		if !bytes.Contains(raw, []byte(want)) {
			t.Fatalf("run.go no longer prints %s; update installer/install.ps1 (Get-VideoCheckVerdict) with it", want)
		}
	}
}

func TestCheckReportsUnreadableConfigAsFAILConfig(t *testing.T) {
	var out, errOut bytes.Buffer
	code := Check(filepath.Join(t.TempDir(), "none.yaml"), &out, &errOut)
	if code != 1 || !strings.HasPrefix(errOut.String(), "FAIL config:") {
		t.Fatalf("code=%d stderr=%q", code, errOut.String())
	}
}
