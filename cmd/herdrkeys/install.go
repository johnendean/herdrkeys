package main

// Installing herdrkeys as a program of its own, started at login, rather than
// as a plugin of the Herdr TUI (ADR 0024).
//
// The one-line install scripts download a release binary, check it, and run
// its `install`, which copies it to where it lives and registers it to start
// at login. `update` does the same from inside, and `uninstall` undoes it.

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/johnendean/herdrkeys/internal/config"
	"github.com/johnendean/herdrkeys/internal/instance"
)

// repo is where releases come from.
const repo = "johnendean/herdrkeys"

// noStart is set for CI and tests: install the binary, and register and
// start nothing -- a runner has no login session to register with, and no
// boards to start for.
func noStart() bool { return os.Getenv("HERDRKEYS_NO_START") != "" }

// installedPath is where the installed binary lives: beside hc and
// herdr-app in ~/.local/bin, or under %LOCALAPPDATA%\Programs on Windows.
// HERDRKEYS_INSTALL_DIR moves it, for tests.
func installedPath() (string, error) {
	dir := os.Getenv("HERDRKEYS_INSTALL_DIR")
	if dir == "" {
		if runtime.GOOS == "windows" {
			local := os.Getenv("LOCALAPPDATA")
			if local == "" {
				return "", errors.New("LOCALAPPDATA is not set")
			}
			dir = filepath.Join(local, "Programs", "herdrkeys")
		} else {
			home, err := os.UserHomeDir()
			if err != nil {
				return "", err
			}
			dir = filepath.Join(home, ".local", "bin")
		}
	}
	name := "herdrkeys"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	return filepath.Join(dir, name), nil
}

// place puts the binary at from in dest, replacing whatever is there.
//
// Through a file beside dest and a rename, so dest is never half written. A
// running daemon keeps the file it started from: on Windows, which will not
// replace a running program's file, that one is moved aside to `.old` first,
// and cleared on the next install.
func place(from, dest string) error {
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return err
	}
	src, err := os.Open(from)
	if err != nil {
		return err
	}
	defer src.Close()
	tmp := dest + ".new"
	out, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, src); err != nil {
		out.Close()
		os.Remove(tmp)
		return err
	}
	if err := out.Close(); err != nil {
		os.Remove(tmp)
		return err
	}
	if runtime.GOOS == "windows" {
		old := dest + ".old"
		os.Remove(old) // a daemon from two installs ago may still hold it
		if _, err := os.Stat(dest); err == nil {
			if err := os.Rename(dest, old); err != nil {
				os.Remove(tmp)
				return err
			}
		}
	}
	if err := os.Rename(tmp, dest); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}

func samePath(a, b string) bool {
	ra, errA := filepath.EvalSymlinks(a)
	rb, errB := filepath.EvalSymlinks(b)
	if errA != nil || errB != nil {
		return filepath.Clean(a) == filepath.Clean(b)
	}
	if runtime.GOOS == "windows" {
		return strings.EqualFold(ra, rb)
	}
	return ra == rb
}

// startInstalled starts the installed daemon, which takes over from any
// other build running, and reports what it said.
func startInstalled(dest string, stdout io.Writer) error {
	cmd := exec.Command(dest, "start")
	cmd.Stdout, cmd.Stderr = stdout, stdout
	return cmd.Run()
}

// startUpdated starts a build just put in place of another, through the
// login item where that can start it.
func startUpdated(dest, version string, stdout io.Writer) error {
	if !login.registered() || !login.startsNow() {
		return startInstalled(dest, stdout)
	}
	return startByLogin(dest, version, stdout)
}

// startsByLogin is whether `start`, run as self, should leave starting to the
// login item: it can, it is not what ran this, and self is the build it
// starts. A build run from a checkout starts itself.
func startsByLogin(self string) bool {
	dest, err := installedPath()
	return err == nil && samePath(self, dest) &&
		login.registered() && login.startsNow() && !login.startedThis()
}

// startByLogin has the login item start the daemon.
//
// On macOS a daemon started from a terminal would count as part of whichever
// app that belongs to, and be asked about and allowed to type as that app (ADR
// 0017).
//
// launchd reports the agent loaded whether or not its program then ran, and
// macOS has been seen to kill a replaced binary's first start under launchd
// (a launch constraint violation) and allow the next. So this waits to see
// the new daemon, and tries once more.
func startByLogin(dest, version string, stdout io.Writer) error {
	for try := 0; try < 2; try++ {
		if err := login.register(dest, stdout); err != nil {
			return err
		}
		if daemonStarted(version) {
			fmt.Fprintf(stdout, "herdrkeys: %s is running\n", version)
			return nil
		}
	}
	return fmt.Errorf("the login item was loaded, but no %s daemon is running; try herdrkeys install", version)
}

// daemonStarted waits for a daemon of this version to be the one running. A
// variable for tests. Longer than takeOver waits for the old one to stop.
var daemonStarted = func(version string) bool {
	dir := config.System().StateDir()
	for deadline := time.Now().Add(15 * time.Second); time.Now().Before(deadline); time.Sleep(100 * time.Millisecond) {
		if running, up := instance.Running(dir); up && running.Version == version {
			return true
		}
	}
	return false
}

// install copies this binary into place, registers it to start at login and
// starts it. Run by the install scripts; safe to run again.
func install(stdout, stderr io.Writer) int {
	dest, err := installedPath()
	if err != nil {
		fmt.Fprintln(stderr, "herdrkeys:", err)
		return 1
	}
	self, err := os.Executable()
	if err != nil {
		fmt.Fprintln(stderr, "herdrkeys:", err)
		return 1
	}
	if !samePath(self, dest) {
		if err := place(self, dest); err != nil {
			fmt.Fprintln(stderr, "herdrkeys: cannot install:", err)
			return 1
		}
	}
	fmt.Fprintf(stdout, "herdrkeys: installed %s at %s\n", Version, dest)
	if noStart() {
		return 0
	}
	if err := login.register(dest, stdout); err != nil {
		fmt.Fprintln(stderr, "herdrkeys: cannot start at login:", err)
		return 1
	}
	fmt.Fprintf(stdout, "herdrkeys: starts at login (%s)\n", login.describe())
	if !login.startsNow() {
		if err := startInstalled(dest, stdout); err != nil {
			fmt.Fprintln(stderr, "herdrkeys: cannot start the daemon:", err)
			return 1
		}
	}
	if !onPath(filepath.Dir(dest)) {
		fmt.Fprintf(stdout, "herdrkeys: %s is not on your PATH; run it by its full path, or add the folder\n", filepath.Dir(dest))
	}
	return 0
}

func onPath(dir string) bool {
	for _, entry := range filepath.SplitList(os.Getenv("PATH")) {
		if entry != "" && samePath(entry, dir) {
			return true
		}
	}
	return false
}

// uninstall stops the daemon, stops it starting at login, and removes the
// installed binary. Config and the log are left where they are.
func uninstall(stdout, stderr io.Writer) int {
	dest, err := installedPath()
	if err != nil {
		fmt.Fprintln(stderr, "herdrkeys:", err)
		return 1
	}
	// Unregistered first, so nothing starts it again while it stops.
	if err := login.unregister(); err != nil {
		fmt.Fprintln(stderr, "herdrkeys: cannot stop it starting at login:", err)
		return 1
	}
	if code := stop(stdout); code != 0 {
		return code
	}
	if err := removeBinary(dest); err != nil && !errors.Is(err, os.ErrNotExist) {
		fmt.Fprintln(stderr, "herdrkeys: cannot remove", dest+":", err)
		return 1
	}
	os.Remove(dest + ".old")
	env := config.System()
	fmt.Fprintf(stdout, "herdrkeys: uninstalled; config in %s and the log in %s are kept\n", env.UserConfigDir(), env.StateDir())
	return 0
}

// removeBinary removes the installed binary, even when it is the one
// running this: Windows will not delete a running program's file, but will
// move it, so there it goes to the temp folder first.
func removeBinary(dest string) error {
	if runtime.GOOS == "windows" {
		if self, err := os.Executable(); err == nil && samePath(self, dest) {
			aside := filepath.Join(os.TempDir(), fmt.Sprintf("herdrkeys-removed-%d.exe", time.Now().UnixNano()))
			return os.Rename(dest, aside)
		}
	}
	return os.Remove(dest)
}

// -- update ------------------------------------------------------------------

// Where releases are read from. Variables so tests can stand in for GitHub.
var (
	latestURL    = "https://github.com/" + repo + "/releases/latest"
	assetURL     = "https://github.com/" + repo + "/releases/download/%s/%s"
	checksumsURL = "https://raw.githubusercontent.com/" + repo + "/%s/checksums.txt"
	httpClient   = &http.Client{Timeout: 60 * time.Second}
)

// assetName is the release asset for this platform.
func assetName() string {
	name := "herdrkeys-" + runtime.GOOS + "-" + runtime.GOARCH
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	return name
}

// latestTag is the newest release's tag, read from where GitHub's
// /releases/latest redirects -- no API, so no rate limit to hit.
func latestTag() (string, error) {
	client := *httpClient
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := client.Get(latestURL)
	if err != nil {
		return "", err
	}
	resp.Body.Close()
	where := resp.Header.Get("Location")
	tag := where[strings.LastIndex(where, "/")+1:]
	if resp.StatusCode/100 != 3 || !strings.HasPrefix(tag, "v") {
		return "", fmt.Errorf("no latest release at %s (HTTP %d)", latestURL, resp.StatusCode)
	}
	return tag, nil
}

func fetch(url string) ([]byte, error) {
	resp, err := httpClient.Get(url)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s: HTTP %d", url, resp.StatusCode)
	}
	return io.ReadAll(resp.Body)
}

// wantSum is asset's SHA-256 in a checksums.txt.
func wantSum(sums []byte, asset string) (string, error) {
	for _, line := range strings.Split(string(sums), "\n") {
		fields := strings.Fields(line)
		if len(fields) == 2 && fields[1] == asset {
			return fields[0], nil
		}
	}
	return "", fmt.Errorf("no checksum for %s", asset)
}

// newer reports whether version a is newer than b, both `x.y.z`.
func newer(a, b string) bool {
	pa, pb := strings.Split(a, "."), strings.Split(b, ".")
	for i := range max(len(pa), len(pb)) {
		var na, nb int
		if i < len(pa) {
			na, _ = strconv.Atoi(pa[i])
		}
		if i < len(pb) {
			nb, _ = strconv.Atoi(pb[i])
		}
		if na != nb {
			return na > nb
		}
	}
	return false
}

// update installs the latest release over the installed one, if it is
// newer, and starts it, which takes over from the daemon running.
//
// The binary is checked against checksums.txt in the tagged commit, which
// the release workflow refuses to publish without reproducing (ADR 0021):
// the same check the install scripts make.
func update(stdout, stderr io.Writer) int {
	dest, err := installedPath()
	if err != nil {
		fmt.Fprintln(stderr, "herdrkeys:", err)
		return 1
	}
	if _, err := os.Stat(dest); err != nil {
		fmt.Fprintf(stderr, "herdrkeys: not installed at %s; install it with the line in the README\n", dest)
		return 1
	}
	tag, err := latestTag()
	if err != nil {
		fmt.Fprintln(stderr, "herdrkeys: cannot find the latest release:", err)
		return 1
	}
	installed := installedVersion(dest)
	latest := strings.TrimPrefix(tag, "v")
	if !newer(latest, installed) {
		fmt.Fprintf(stdout, "herdrkeys: %s is up to date (latest release %s)\n", installed, latest)
		return 0
	}
	asset := assetName()
	sums, err := fetch(fmt.Sprintf(checksumsURL, tag))
	if err != nil {
		fmt.Fprintln(stderr, "herdrkeys: cannot read the checksums:", err)
		return 1
	}
	want, err := wantSum(sums, asset)
	if err != nil {
		fmt.Fprintln(stderr, "herdrkeys:", err)
		return 1
	}
	fmt.Fprintf(stdout, "herdrkeys: downloading %s %s\n", asset, latest)
	binary, err := fetch(fmt.Sprintf(assetURL, tag, asset))
	if err != nil {
		fmt.Fprintln(stderr, "herdrkeys: download failed:", err)
		return 1
	}
	sum := sha256.Sum256(binary)
	if got := hex.EncodeToString(sum[:]); got != want {
		fmt.Fprintf(stderr, "herdrkeys: checksum mismatch for %s: expected %s, got %s; not installing\n", asset, want, got)
		return 1
	}
	download := dest + ".download"
	if err := os.WriteFile(download, binary, 0o755); err != nil {
		fmt.Fprintln(stderr, "herdrkeys:", err)
		return 1
	}
	defer os.Remove(download)
	if err := place(download, dest); err != nil {
		fmt.Fprintln(stderr, "herdrkeys: cannot install:", err)
		return 1
	}
	fmt.Fprintf(stdout, "herdrkeys: updated %s -> %s\n", installed, latest)
	if noStart() {
		return 0
	}
	if err := startUpdated(dest, latest, stdout); err != nil {
		fmt.Fprintln(stderr, "herdrkeys: cannot start the new build:", err)
		return 1
	}
	return 0
}

// installedVersion is what the installed binary says it is: not this
// process's, which may be a different build run from elsewhere.
func installedVersion(dest string) string {
	out, err := exec.Command(dest, "version").Output()
	if err != nil {
		return "0"
	}
	fields := strings.Fields(string(out))
	if len(fields) == 2 {
		return fields[1]
	}
	return "0"
}

// installReport is doctor's line about the install.
func installReport() string {
	dest, err := installedPath()
	if err != nil {
		return "UNKNOWN  (" + err.Error() + ")"
	}
	if _, err := os.Stat(dest); err != nil {
		return "not installed  (see the README's install line)"
	}
	where := installedVersion(dest) + " at " + dest
	if !login.registered() {
		return where + "  NOT STARTED AT LOGIN  (herdrkeys install)"
	}
	return where + ", starts at login (" + login.describe() + ")"
}
