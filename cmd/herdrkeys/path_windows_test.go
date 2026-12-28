package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/windows/registry"
)

// ownEnvironment is a registry key standing in for the user's variables.
func ownEnvironment(t *testing.T) registry.Key {
	t.Helper()
	was := environmentKey
	environmentKey = fmt.Sprintf(`Software\herdrkeys-test-%d`, os.Getpid())
	k, _, err := registry.CreateKey(registry.CURRENT_USER, environmentKey, registry.ALL_ACCESS)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		k.Close()
		registry.DeleteKey(registry.CURRENT_USER, environmentKey)
		environmentKey = was
	})
	return k
}

func TestInstallingJoinsTheUsersPathAndUninstallingLeavesIt(t *testing.T) {
	k := ownEnvironment(t)
	t.Setenv("HERDRKEYS_INSTALL_DIR", "")
	t.Setenv("LOCALAPPDATA", t.TempDir())
	t.Setenv("PATH", `C:\Windows`)
	dest, err := installedPath()
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Dir(dest)
	for _, c := range []struct {
		kind uint32
		set  func(name, value string) error
	}{{registry.SZ, k.SetStringValue}, {registry.EXPAND_SZ, k.SetExpandStringValue}} {
		const before = `%USERPROFILE%\bin;C:\Go`
		if err := c.set("Path", before); err != nil {
			t.Fatal(err)
		}
		var out bytes.Buffer
		joinPath(dest, &out)
		joinPath(dest, &out) // installing again adds nothing
		got, kind, err := k.GetStringValue("Path")
		if err != nil || got != before+";"+dir || kind != c.kind {
			t.Fatalf("%q kind %d %v: %s", got, kind, err, out.String())
		}
		if !strings.Contains(out.String(), "open a new terminal") {
			t.Fatal(out.String())
		}
		leavePath(dest, &out)
		if got, kind, _ := k.GetStringValue("Path"); got != before || kind != c.kind {
			t.Fatalf("%q kind %d", got, kind)
		}
	}
}

func TestAUserWithNoPathOfTheirOwnGetsOne(t *testing.T) {
	k := ownEnvironment(t)
	if err := addToUserPath(`C:\herdrkeys`); err != nil {
		t.Fatal(err)
	}
	if got, kind, err := k.GetStringValue("Path"); err != nil || got != `C:\herdrkeys` || kind != registry.EXPAND_SZ {
		t.Fatalf("%q kind %d %v", got, kind, err)
	}
}
