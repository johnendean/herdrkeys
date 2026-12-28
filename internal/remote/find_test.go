package remote

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestHerdrIsFoundWhereItsInstallersPutIt(t *testing.T) {
	home := t.TempDir()
	t.Setenv("PATH", t.TempDir()) // as in a session from before Herdr was installed
	t.Setenv("HOME", home)
	t.Setenv("LOCALAPPDATA", home)
	put := func(parts ...string) string {
		path := filepath.Join(append([]string{home}, parts...)...)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, nil, 0o755); err != nil {
			t.Fatal(err)
		}
		return path
	}
	expect := func(name, want string) {
		t.Helper()
		if got := Find(name); got != want {
			t.Errorf("%s: %q, want %q", name, got, want)
		}
	}
	if runtime.GOOS != "windows" {
		expect("hc", put(".local", "bin", "hc"))
		expect("herdr-app", put(".local", "bin", "herdr-app"))
		return
	}
	expect("hc", "hc")
	expect("hc", put("Programs", "herdr-core", "herdr-core.exe"))
	expect("hc", put("Programs", "herdr-core", "hc.exe"))
	expect("herdr-app", put("Programs", "herdr-app", "herdr-app.exe"))
}
