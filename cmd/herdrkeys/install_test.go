package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// isolated points the install somewhere of the test's own, registering and
// starting nothing.
func isolated(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("HERDRKEYS_INSTALL_DIR", dir)
	t.Setenv("HERDRKEYS_NO_START", "1")
	dest, err := installedPath()
	if err != nil {
		t.Fatal(err)
	}
	return dest
}

func TestInstallCopiesThisBinaryIntoPlace(t *testing.T) {
	dest := isolated(t)
	var out bytes.Buffer
	if code := install(&out, &out); code != 0 {
		t.Fatalf("%d %s", code, out.String())
	}
	self, _ := os.Executable()
	want, _ := os.ReadFile(self)
	got, err := os.ReadFile(dest)
	if err != nil || !bytes.Equal(got, want) {
		t.Fatalf("%v: the installed binary is this one", err)
	}
	if code := install(&out, &out); code != 0 {
		t.Fatal("installing again is fine")
	}
}

func TestPlacingReplacesWithoutLeavingAHalfWrittenFile(t *testing.T) {
	dir := t.TempDir()
	dest := filepath.Join(dir, "herdrkeys")
	from := filepath.Join(dir, "from")
	os.WriteFile(dest, []byte("old"), 0o755)
	os.WriteFile(from, []byte("new"), 0o644)
	if err := place(from, dest); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(dest); string(got) != "new" {
		t.Fatalf("%q", got)
	}
	if _, err := os.Stat(dest + ".new"); err == nil {
		t.Fatal("the temporary file is left behind")
	}
	if info, _ := os.Stat(dest); runtime.GOOS != "windows" && info.Mode()&0o100 == 0 {
		t.Fatal("not executable")
	}
}

func TestTheInstallFolderIsLookedForWholeOnThePath(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir+"-not"+string(os.PathListSeparator)+filepath.Join(dir, "sub"))
	if onPath(dir) {
		t.Fatal("a folder whose name starts the same is not this one")
	}
	t.Setenv("PATH", "/x"+string(os.PathListSeparator)+dir)
	if !onPath(dir) {
		t.Fatal("it is there")
	}
}

func TestVersionsCompareAsNumbers(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want bool
	}{
		{"0.2.10", "0.2.9", true}, {"0.3.0", "0.2.9", true}, {"0.2.2", "0.2.2", false},
		{"0.2.1", "0.2.2", false}, {"1.0", "0.9.9", true}, {"0.2.2", "0", true},
	} {
		if got := newer(c.a, c.b); got != c.want {
			t.Errorf("newer(%s, %s) = %v", c.a, c.b, got)
		}
	}
}

func TestTheSumIsTheAssetsLine(t *testing.T) {
	sums := []byte("aaa  herdrkeys-darwin-amd64\nbbb  herdrkeys-darwin-arm64\n")
	if got, err := wantSum(sums, "herdrkeys-darwin-arm64"); err != nil || got != "bbb" {
		t.Fatalf("%q %v", got, err)
	}
	if _, err := wantSum(sums, "herdrkeys-windows-arm64.exe"); err == nil {
		t.Fatal("no line, no sum")
	}
}

// fakeReleases stands in for GitHub: a latest release, its checksums and its
// asset, which can be tampered with.
func fakeReleases(t *testing.T, tag string, binary []byte, tampered bool) {
	t.Helper()
	sum := sha256.Sum256(binary)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/latest":
			http.Redirect(w, r, "/releases/tag/"+tag, http.StatusFound)
		case r.URL.Path == "/sums/"+tag:
			fmt.Fprintf(w, "%s  %s\n", hex.EncodeToString(sum[:]), assetName())
		case r.URL.Path == "/download/"+tag+"/"+assetName():
			if tampered {
				w.Write(append(append([]byte{}, binary...), 'x'))
				return
			}
			w.Write(binary)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)
	was := [3]string{latestURL, assetURL, checksumsURL}
	t.Cleanup(func() { latestURL, assetURL, checksumsURL = was[0], was[1], was[2] })
	latestURL = server.URL + "/latest"
	assetURL = server.URL + "/download/%s/%s"
	checksumsURL = server.URL + "/sums/%s"
}

// fakeInstalled is an installed "binary" that says it is version.
func fakeInstalled(t *testing.T, dest, version string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the stand-in binary is a shell script")
	}
	script := "#!/bin/sh\necho herdrkeys " + version + "\n"
	if err := os.WriteFile(dest, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
}

func TestUpdateInstallsANewerReleaseOnceChecked(t *testing.T) {
	dest := isolated(t)
	fakeInstalled(t, dest, "0.2.2")
	release := []byte("#!/bin/sh\necho herdrkeys 0.3.0\n")
	fakeReleases(t, "v0.3.0", release, false)
	var out bytes.Buffer
	if code := update(&out, &out); code != 0 {
		t.Fatalf("%d %s", code, out.String())
	}
	if got, _ := os.ReadFile(dest); !bytes.Equal(got, release) || !strings.Contains(out.String(), "updated 0.2.2 -> 0.3.0") {
		t.Fatalf("%q %s", got, out.String())
	}
	out.Reset()
	if code := update(&out, &out); code != 0 || !strings.Contains(out.String(), "up to date") {
		t.Fatalf("%d %s: the release just installed is not newer", code, out.String())
	}
}

func TestUpdateRefusesABinaryThatDoesNotMatchItsSum(t *testing.T) {
	dest := isolated(t)
	fakeInstalled(t, dest, "0.2.2")
	before, _ := os.ReadFile(dest)
	fakeReleases(t, "v0.3.0", []byte("#!/bin/sh\necho herdrkeys 0.3.0\n"), true)
	var out bytes.Buffer
	if code := update(&out, &out); code == 0 || !strings.Contains(out.String(), "checksum mismatch") {
		t.Fatalf("%d %s", code, out.String())
	}
	if after, _ := os.ReadFile(dest); !bytes.Equal(after, before) {
		t.Fatal("a tampered binary was installed")
	}
}

func TestUpdateNeedsAnInstallToUpdate(t *testing.T) {
	isolated(t)
	var out bytes.Buffer
	if code := update(&out, &out); code == 0 || !strings.Contains(out.String(), "not installed") {
		t.Fatalf("%d %s", code, out.String())
	}
}
