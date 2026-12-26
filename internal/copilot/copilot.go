// Package copilot is how much of the Copilot plan has gone, for the CN001's
// strip (ADR 0020).
//
// Asked of GitHub with the `gh` CLI's own login, read and never written: the
// same rule as Claude's credential (ADR 0019). The endpoint,
// `copilot_internal/user`, is the one Copilot's own clients ask for their
// quota. It is undocumented, so anything it says that does not parse is
// "usage unknown".
//
// Copilot has one limit that can run out, a monthly allowance of premium
// requests. Chat and completions are unlimited on a paid plan. Where overage
// is permitted, spending the allowance means paying for what follows, not
// stopping, so the plan does not stop you there.
package copilot

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"os/exec"
	"strings"
	"time"

	"github.com/johnendean/herdrkeys/internal/remote"
	"github.com/johnendean/herdrkeys/internal/usage"
)

// URL is a variable so tests can stand in for GitHub.
var URL = "https://api.github.com/copilot_internal/user"

// ghTimeout: `gh auth token` reads a file or the Keychain and asks nothing,
// so a run this long has stalled. Unlike `security`, there is no dialog it
// may be waiting on.
var ghTimeout = 10 * time.Second

// FindGH is where gh is, or "" with none to be found. A variable so tests
// can stand in for it.
var FindGH = func() string {
	if found := remote.Find("gh"); found != "gh" {
		return found
	}
	return ""
}

// RunGH runs gh with args and returns what it printed. A variable so tests
// can stand in for it.
var RunGH = func(ctx context.Context, args ...string) ([]byte, error) {
	return remote.Run(ctx, nil, "gh", args...)
}

// ReadToken is the gh CLI's token for github.com.
//
// No gh at all is CredentialRefused: it will not appear mid-run. Being logged
// out is only unknown for now, since logging in fixes it, and asking gh
// raises no dialog to be careful of.
func ReadToken() (string, error) {
	if FindGH() == "" {
		return "", &usage.CredentialRefused{Reason: "no gh CLI found; install it and run `gh auth login`"}
	}
	ctx, cancel := context.WithTimeout(context.Background(), ghTimeout)
	defer cancel()
	out, err := RunGH(ctx, "auth", "token", "--hostname", "github.com")
	if ctx.Err() != nil {
		return "", usage.Unknown("gh auth token did not answer in %gs", ghTimeout.Seconds())
	}
	var exited *exec.ExitError
	if err != nil && !errors.As(err, &exited) {
		return "", &usage.CredentialRefused{Reason: "cannot run gh: " + err.Error()}
	}
	token := strings.TrimSpace(string(out))
	if err != nil || token == "" {
		return "", usage.Unknown("gh is not logged in to github.com; run `gh auth login`")
	}
	return token, nil
}

// Fetch asks GitHub, and returns the response body.
func Fetch(token string) ([]byte, error) {
	return usage.Get(URL, map[string]string{
		"Authorization": "token " + token,
		"Accept":        "application/json",
	}, "GitHub", "run `gh auth login` again")
}

func reset(fields map[string]json.RawMessage) (time.Time, error) {
	var text string
	if raw, ok := fields["quota_reset_date_utc"]; ok && json.Unmarshal(raw, &text) == nil {
		// Named, never assumed: a moment with no timezone could be any.
		moment, err := time.Parse(time.RFC3339Nano, text)
		if err != nil {
			return time.Time{}, usage.Unknown("unexpected quota_reset_date_utc: %q", text)
		}
		return moment, nil
	}
	// The date alone is the UTC one: GitHub's quotas reset at midnight UTC.
	if raw, ok := fields["quota_reset_date"]; ok && json.Unmarshal(raw, &text) == nil {
		day, err := time.Parse(time.DateOnly, text)
		if err != nil {
			return time.Time{}, usage.Unknown("unexpected quota_reset_date: %q", text)
		}
		return day, nil
	}
	return time.Time{}, usage.Unknown("unexpected response: no quota reset date")
}

// isTrue reports whether raw is JSON true, and only that.
func isTrue(raw json.RawMessage) bool { return strings.TrimSpace(string(raw)) == "true" }

// Parse is the usage a response describes, or an Error for any other shape.
func Parse(payload []byte) (usage.Usage, error) {
	var fields map[string]json.RawMessage
	if json.Unmarshal(payload, &fields) != nil || fields == nil {
		return usage.Usage{}, usage.Unknown("unexpected response: not an object")
	}
	var snapshots map[string]json.RawMessage
	var premium map[string]json.RawMessage
	if json.Unmarshal(fields["quota_snapshots"], &snapshots) != nil ||
		json.Unmarshal(snapshots["premium_interactions"], &premium) != nil || premium == nil {
		return usage.Usage{}, usage.Unknown("unexpected response: no premium_interactions quota")
	}
	overage := isTrue(premium["overage_permitted"])
	if isTrue(premium["unlimited"]) {
		return usage.Usage{Gauges: []usage.Gauge{{Label: "MONTH"}}, Overage: overage}, nil
	}
	// A number, and only a number: true, a string or null is not a
	// percentage, and decoding null into a float64 would quietly read 0.
	raw := premium["percent_remaining"]
	var remaining float64
	if len(raw) == 0 || raw[0] == 'n' || json.Unmarshal(raw, &remaining) != nil {
		return usage.Usage{}, usage.Unknown("unexpected percent_remaining: %s", raw)
	}
	used := 100 - remaining
	if math.IsInf(used, 0) || math.IsNaN(used) {
		return usage.Usage{}, usage.Unknown("unexpected percent_remaining: not a finite number")
	}
	resetsAt, err := reset(fields)
	if err != nil {
		return usage.Usage{}, err
	}
	month := &usage.Limit{Percent: max(0, used), ResetsAt: resetsAt}
	return usage.Usage{Gauges: []usage.Gauge{{Label: "MONTH", Limit: month}}, Overage: overage}, nil
}

// Current is Copilot's usage as GitHub has it now. Blocks.
func Current() (usage.Usage, error) {
	token, err := ReadToken()
	if err != nil {
		return usage.Usage{}, err
	}
	body, err := Fetch(token)
	if err != nil {
		return usage.Usage{}, err
	}
	return Parse(body)
}
