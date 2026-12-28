// Command release builds every release binary reproducibly and writes
// checksums.txt.
//
//	go run ./tools/release          build into dist/ and rewrite checksums.txt
//	go run ./tools/release -check   build, and fail if checksums.txt disagrees
//	go run ./tools/release -sign    the first, with the macOS binaries signed
//	go run ./tools/release -verify DIR
//	                                build, and fail unless the release in DIR
//	                                matches checksums.txt and this source
//
// The install checks each downloaded binary against checksums.txt in the
// tagged commit, so the sums must be committed before the release is tagged,
// which means before CI has built anything. A release is built and signed with
// `-sign` on the Mac that has the Developer ID, and uploaded from there; a
// signature cannot be made twice the same, so CI cannot rebuild it. But the
// build under it is reproducible: the same source and the same Go give the same
// bytes on any machine. CI runs `-verify` on the tag, which compares the
// release with a fresh build, signatures aside, and refuses to publish on any
// other difference. See ADRs 0021 and 0025.
package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
)

// targets are the platforms herdrkeys supports (ADR 0021): macOS and Windows,
// each on both architectures. Every one builds without cgo, from any machine.
var targets = []struct{ goos, goarch string }{
	{"darwin", "amd64"}, {"darwin", "arm64"},
	{"windows", "amd64"}, {"windows", "arm64"},
}

func main() {
	check := flag.Bool("check", false, "fail if checksums.txt does not match a fresh build")
	sign := flag.Bool("sign", false, "sign the macOS binaries with the Developer ID in the keychain")
	verify := flag.String("verify", "", "fail unless the release in this `directory` matches checksums.txt and a fresh build")
	flag.Parse()
	var err error
	switch {
	case *verify != "" && !*check && !*sign:
		err = verifyRelease(*verify)
	case *verify != "" || *check && *sign:
		err = fmt.Errorf("-check, -sign and -verify do not go together")
	default:
		err = run(*check, *sign)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "release:", err)
		os.Exit(1)
	}
}

// pinnedGo is the exact toolchain go.mod names. Another Go version produces
// different bytes, so building with one would publish sums no one can verify.
func pinnedGo() (string, error) {
	data, err := os.ReadFile("go.mod")
	if err != nil {
		return "", err
	}
	m := regexp.MustCompile(`(?m)^go (\S+)`).FindSubmatch(data)
	if m == nil {
		return "", fmt.Errorf("no go line in go.mod")
	}
	return "go" + string(m[1]), nil
}

// asset is what a target's binary is called in a release.
func asset(goos, goarch string) string {
	name := fmt.Sprintf("herdrkeys-%s-%s", goos, goarch)
	if goos == "windows" {
		name += ".exe"
	}
	return name
}

// build builds every target into dist/.
func build() error {
	want, err := pinnedGo()
	if err != nil {
		return err
	}
	if runtime.Version() != want {
		return fmt.Errorf("built with %s, but go.mod pins %s: release builds must use exactly that toolchain", runtime.Version(), want)
	}
	if err := os.MkdirAll("dist", 0o755); err != nil {
		return err
	}
	for _, t := range targets {
		name := asset(t.goos, t.goarch)
		out := filepath.Join("dist", name)
		cmd := exec.Command("go", "build",
			"-trimpath", "-buildvcs=false",
			"-ldflags", "-s -w -buildid=",
			"-o", out, "./cmd/herdrkeys")
		cmd.Env = append(cleanEnv(),
			"CGO_ENABLED=0", "GOOS="+t.goos, "GOARCH="+t.goarch,
			"GOAMD64=v1", "GOARM64=v8.0", "GOFLAGS=", "GOTOOLCHAIN=local")
		cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
		if err := cmd.Run(); err != nil {
			return fmt.Errorf("building %s: %w", name, err)
		}
		fmt.Println("built", out)
	}
	return nil
}

// sumsOf is checksums.txt for the binaries in dir.
func sumsOf(dir string) (string, error) {
	var lines []string
	for _, t := range targets {
		name := asset(t.goos, t.goarch)
		data, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			return "", err
		}
		sum := sha256.Sum256(data)
		lines = append(lines, hex.EncodeToString(sum[:])+"  "+name)
	}
	sort.Slice(lines, func(i, j int) bool { return lines[i][66:] < lines[j][66:] })
	return strings.Join(lines, "\n") + "\n", nil
}

// checkSums fails if the binaries in dir are not the ones in checksums.txt.
func checkSums(dir string) error {
	sums, err := sumsOf(dir)
	if err != nil {
		return err
	}
	committed, err := os.ReadFile("checksums.txt")
	if err != nil {
		return err
	}
	if string(committed) != sums {
		return fmt.Errorf("checksums.txt does not match %s:\n--- committed\n%s--- %s\n%s", dir, committed, dir, sums)
	}
	fmt.Println("checksums.txt matches", dir)
	return nil
}

func run(check, sign bool) error {
	if err := build(); err != nil {
		return err
	}
	if check {
		return checkSums("dist")
	}
	if sign {
		for _, t := range targets {
			if t.goos == "darwin" {
				if err := signMac(filepath.Join("dist", asset(t.goos, t.goarch))); err != nil {
					return err
				}
			}
		}
	}
	sums, err := sumsOf("dist")
	if err != nil {
		return err
	}
	return os.WriteFile("checksums.txt", []byte(sums), 0o644)
}

// identifier and requirement are what macOS ties the permission to type to,
// so every release must keep them (ADR 0025): this name, signed with a
// Developer ID. The team is added by codesign, from the certificate.
const (
	identifier  = "dev.herdrkeys"
	requirement = `=identifier "` + identifier + `" and anchor apple generic` +
		` and certificate 1[field.1.2.840.113635.100.6.2.6] exists` +
		` and certificate leaf[field.1.2.840.113635.100.6.1.13] exists`
)

// signMac signs a binary with the keychain's Developer ID, and checks it.
func signMac(path string) error {
	for _, args := range [][]string{
		{"--force", "--sign", "Developer ID Application", "--identifier", identifier,
			"--options", "runtime", "--timestamp", path},
		{"--verify", "--strict", "-R", requirement, path},
	} {
		if out, err := exec.Command("codesign", args...).CombinedOutput(); err != nil {
			return fmt.Errorf("codesign %s: %w: %s", path, err, bytes.TrimSpace(out))
		}
	}
	fmt.Println("signed", path)
	return nil
}

// verifyRelease checks the release in dir: that it is what checksums.txt
// says, and that it was built from this source.
func verifyRelease(dir string) error {
	if a, err := filepath.Abs(dir); err != nil {
		return err
	} else if b, err := filepath.Abs("dist"); err != nil || a == b {
		return fmt.Errorf("%s is where the fresh build goes; put the release elsewhere", dir)
	}
	if err := checkSums(dir); err != nil {
		return err
	}
	if err := build(); err != nil {
		return err
	}
	for _, t := range targets {
		name := asset(t.goos, t.goarch)
		released, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			return err
		}
		built, err := os.ReadFile(filepath.Join("dist", name))
		if err != nil {
			return err
		}
		if err := sameBuild(released, built, t.goos == "darwin"); err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		fmt.Println(name, "was built from this source")
	}
	return nil
}

// sameBuild fails unless released is built, and for macOS built and signed.
func sameBuild(released, built []byte, mac bool) error {
	if mac {
		var signed bool
		var err error
		if released, signed, err = withoutSignature(released); err != nil {
			return err
		}
		if !signed {
			return fmt.Errorf("not signed")
		}
		if built, _, err = withoutSignature(built); err != nil {
			return err
		}
	}
	if !bytes.Equal(released, built) {
		return fmt.Errorf("does not match a fresh build of this source")
	}
	return nil
}

// cleanEnv drops settings that would change the output, so the caller's
// environment cannot leak into a release build.
func cleanEnv() []string {
	var env []string
	for _, kv := range os.Environ() {
		key, _, _ := strings.Cut(kv, "=")
		switch strings.ToUpper(key) {
		case "CGO_ENABLED", "GOOS", "GOARCH", "GOAMD64", "GOARM64", "GOFLAGS", "GOTOOLCHAIN", "GOEXPERIMENT":
			continue
		}
		env = append(env, kv)
	}
	return env
}
