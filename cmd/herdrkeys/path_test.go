package main

import (
	"strings"
	"testing"
)

func TestTheFolderJoinsAndLeavesAWindowsPath(t *testing.T) {
	const dir = `C:\Users\me\AppData\Local\Programs\herdrkeys`
	expand := func(s string) string {
		return strings.ReplaceAll(s, "%LOCALAPPDATA%", `C:\Users\me\AppData\Local`)
	}
	for _, c := range []struct{ name, before, with, without string }{
		{"none yet", ``, dir, ``},
		{"others", `%USERPROFILE%\bin;C:\Go`, `%USERPROFILE%\bin;C:\Go;` + dir, `%USERPROFILE%\bin;C:\Go`},
		{"a trailing semicolon", `C:\Go;`, `C:\Go;` + dir, `C:\Go;`},
		{"already there", `C:\A;` + dir + `;C:\B`, `C:\A;` + dir + `;C:\B`, `C:\A;C:\B`},
		{"in another case, with a backslash", strings.ToUpper(dir) + `\;C:\B`, strings.ToUpper(dir) + `\;C:\B`, `C:\B`},
		{"by a variable, quoted", `"%LOCALAPPDATA%\Programs\herdrkeys";C:\B`, `"%LOCALAPPDATA%\Programs\herdrkeys";C:\B`, `C:\B`},
		{"one that starts the same", dir + `-not`, dir + `-not;` + dir, dir + `-not`},
	} {
		if got := withEntry(c.before, dir, expand); got != c.with {
			t.Errorf("%s: with it, %q", c.name, got)
		}
		if got := withoutEntry(c.before, dir, expand); got != c.without {
			t.Errorf("%s: without it, %q", c.name, got)
		}
	}
}

func TestAFolderChosenByHandIsNotTakenOffThePath(t *testing.T) {
	t.Setenv("HERDRKEYS_INSTALL_DIR", t.TempDir())
	if ownsFolder() {
		t.Fatal("other programs may be in it")
	}
}
