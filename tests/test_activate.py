from herdrkeys import activate


def chain(monkeypatch, rows):
    monkeypatch.setattr(activate, "_processes", lambda: rows)


def test_finds_the_terminal_that_is_an_ancestor(monkeypatch):
    # iTerm 3.6: the app itself is up the chain.
    chain(monkeypatch, [
        (10, 9, "herdr"),
        (9, 8, "-zsh"),
        (8, 7, "/usr/bin/login -fpl john /bin/zsh"),
        (7, 6, "iTermServer-3.6.11"),
        (6, 1, "/Applications/iTerm.app/Contents/MacOS/iTerm2"),
    ])
    assert activate.detect_host_app() == "/Applications/iTerm.app"


def test_finds_the_terminal_named_only_in_an_argument(monkeypatch):
    # iTerm 3.7: the session server is detached and lives outside the bundle,
    # so the only trace of the app is in what `login` was asked to run.
    chain(monkeypatch, [
        (30373, 30372, "/Users/john/.local/bin/herdr server"),
        (30372, 30212, "herdr"),
        (30212, 30211, "-zsh"),
        (30211, 30206, "/usr/bin/login -fpl john /Applications/iTerm.app/Contents/MacOS/ShellLauncher --launch_shell"),
        (30206, 1, "/Users/john/Library/Application Support/iTerm2/iTermServer-3.7.2 /Users/john/Library/Application Support/iTerm2/iterm2-daemon-1.socket"),
    ])
    assert activate.detect_host_app() == "/Applications/iTerm.app"


def test_an_app_name_with_spaces_survives(monkeypatch):
    chain(monkeypatch, [
        (3, 2, "herdr"),
        (2, 1, "/Applications/Visual Studio Code.app/Contents/MacOS/Electron"),
    ])
    assert activate.detect_host_app() == "/Applications/Visual Studio Code.app"


def test_no_client_means_no_answer(monkeypatch):
    chain(monkeypatch, [(5, 1, "/Users/john/.local/bin/herdr server")])
    assert activate.detect_host_app() is None


def test_the_desktop_app_is_not_the_terminal_hosting_the_tui(monkeypatch):
    # Herdr's desktop app runs a `herdr-core connect` of its own. Taken for a
    # TUI client, it made every press raise Herdr.app instead of the terminal
    # the agent was in -- and it is listed first, having the lower pid.
    chain(monkeypatch, [
        (33582, 1, "/Applications/Herdr.app/Contents/MacOS/Herdr"),
        (33649, 33582, "/Users/john/.local/bin/herdr-core connect"),
        (58676, 1, "/Users/john/.local/bin/herdr server"),
        (83776, 1, "/Users/john/.local/bin/herdr-core --hc-launchd /tmp/hc-launchd-83770/ready"),
        (83987, 83776, "/Users/john/.local/share/herdr-core/active/Herdr Core.app/Contents/MacOS/herdr-core hold --socket /x.sock"),
        (77538, 1, "/Users/john/Library/Application Support/iTerm2/iTermServer-3.7.7 /Users/john/Library/Application Support/iTerm2/iterm2-daemon-1.socket"),
        (77541, 77538, "/usr/bin/login -fpl john /Applications/iTerm.app/Contents/MacOS/ShellLauncher --launch_shell"),
        (77542, 77541, "-zsh"),
        (77710, 77542, "herdr"),
    ])
    assert activate.detect_host_app() == "/Applications/iTerm.app"


def test_only_the_desktop_app_running_is_no_answer(monkeypatch):
    chain(monkeypatch, [
        (33582, 1, "/Applications/Herdr.app/Contents/MacOS/Herdr"),
        (33649, 33582, "/Users/john/.local/bin/herdr-core connect"),
    ])
    assert activate.detect_host_app() is None


def test_a_client_started_by_path_or_with_options_is_still_a_client(monkeypatch):
    chain(monkeypatch, [
        (3, 2, "/Users/john/.local/bin/herdr --session work"),
        (2, 1, "/Applications/Ghostty.app/Contents/MacOS/ghostty"),
    ])
    assert activate.detect_host_app() == "/Applications/Ghostty.app"
