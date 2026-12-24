package copilot

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/johnendean/herdrkeys/internal/usage"
)

var resetAt = time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)

// Trimmed from a real response for an individual Pro plan: the endpoint
// returns many more fields, and every one but these is ignored.
const response = `{
  "copilot_plan": "individual_pro",
  "quota_reset_date": "2026-12-01",
  "quota_reset_date_utc": "2026-12-01T00:00:00.000Z",
  "quota_snapshots": {
    "chat": {"entitlement": 0, "percent_remaining": 100.0, "unlimited": true, "overage_permitted": false},
    "completions": {"entitlement": 0, "percent_remaining": 100.0, "unlimited": true, "overage_permitted": false},
    "premium_interactions": {"entitlement": 7000, "remaining": 5573, "percent_remaining": 79.6,
      "unlimited": false, "overage_permitted": true, "overage_count": 0}
  }
}`

// premium is the response with premium_interactions' fields changed; a nil
// value deletes the field.
func premium(t *testing.T, changes map[string]any) []byte {
	t.Helper()
	var r map[string]any
	if err := json.Unmarshal([]byte(response), &r); err != nil {
		t.Fatal(err)
	}
	p := r["quota_snapshots"].(map[string]any)["premium_interactions"].(map[string]any)
	for k, v := range changes {
		p[k] = v
	}
	out, _ := json.Marshal(r)
	return out
}

func parse(t *testing.T, payload []byte) usage.Usage {
	t.Helper()
	u, err := Parse(payload)
	if err != nil {
		t.Fatal(err)
	}
	return u
}

func TestTheMonthIsPremiumRequestsUsedCountingToTheReset(t *testing.T) {
	u := parse(t, []byte(response))
	if len(u.Gauges) != 1 || u.Gauges[0].Label != "MONTH" {
		t.Fatalf("%+v", u)
	}
	month := u.Gauges[0].Limit
	if month.Percent < 20.39 || month.Percent > 20.41 || !month.ResetsAt.Equal(resetAt) {
		t.Fatalf("%+v", month)
	}
}

func TestOveragePermittedMeansASpentMonthDoesNotStopYou(t *testing.T) {
	if parse(t, []byte(response)).Stops() {
		t.Fatal("overage is permitted")
	}
	if !parse(t, premium(t, map[string]any{"overage_permitted": false})).Stops() {
		t.Fatal("overage is not permitted")
	}
}

func TestTheDateAloneResetsAtMidnightUTC(t *testing.T) {
	payload := strings.Replace(response, `"quota_reset_date_utc": "2026-12-01T00:00:00.000Z",`, "", 1)
	if got := parse(t, []byte(payload)).Gauges[0].Limit.ResetsAt; !got.Equal(resetAt) {
		t.Fatalf("%v", got)
	}
}

func TestAnUnlimitedAllowanceHasNoWindow(t *testing.T) {
	u := parse(t, premium(t, map[string]any{"unlimited": true}))
	if len(u.Gauges) != 1 || u.Gauges[0].Label != "MONTH" || u.Gauges[0].Limit != nil || u.Stops() {
		t.Fatalf("%+v", u)
	}
}

func TestOveragePastTheAllowanceReadsAsSpent(t *testing.T) {
	if !parse(t, premium(t, map[string]any{"percent_remaining": -5.0})).Gauges[0].Limit.Spent() {
		t.Fatal("past the allowance is spent")
	}
}

func TestAnyOtherShapeIsUsageUnknown(t *testing.T) {
	for _, payload := range []string{
		`null`, `[]`, `{}`, `"text"`,
		strings.Replace(response, `"quota_snapshots": {`, `"quota_snapshots": null, "x": {`, 1),
		`{"quota_snapshots": {"chat": {}}}`,
		string(premium(t, map[string]any{"percent_remaining": "79"})),
		string(premium(t, map[string]any{"percent_remaining": true})),
		string(premium(t, map[string]any{"percent_remaining": nil})),
		strings.Replace(response, `"2026-12-01T00:00:00.000Z"`, `"soon"`, 1),
		strings.Replace(response, `"2026-12-01T00:00:00.000Z"`, `"2026-12-01T00:00:00"`, 1),
		strings.NewReplacer(`"quota_reset_date_utc": "2026-12-01T00:00:00.000Z",`, "", `"quota_reset_date": "2026-12-01",`, "").Replace(response),
		strings.Replace(response, `"percent_remaining": 79.6`, `"percent_remaining": 1e999`, 1),
	} {
		var unknown *usage.Error
		if _, err := Parse([]byte(payload)); !errors.As(err, &unknown) {
			t.Fatalf("%s: %v", payload, err)
		}
	}
}

// standIn replaces gh for a test: found or not, and what it says.
func standIn(t *testing.T, found bool, run func(ctx context.Context, args ...string) ([]byte, error)) {
	t.Helper()
	findWas, runWas := FindGH, RunGH
	t.Cleanup(func() { FindGH, RunGH = findWas, runWas })
	FindGH = func() string {
		if found {
			return "/opt/homebrew/bin/gh"
		}
		return ""
	}
	RunGH = run
}

func TestTheTokenIsGhsOwnForGithubCom(t *testing.T) {
	var asked []string
	standIn(t, true, func(_ context.Context, args ...string) ([]byte, error) {
		asked = args
		return []byte("gho_abc\n"), nil
	})
	token, err := ReadToken()
	if err != nil || token != "gho_abc" || strings.Join(asked, " ") != "auth token --hostname github.com" {
		t.Fatalf("%q %v %v", token, err, asked)
	}
}

func TestNoGhIsRefusedForTheRunButLoggedOutIsOnlyUnknownForNow(t *testing.T) {
	standIn(t, false, nil)
	var refused *usage.CredentialRefused
	if _, err := ReadToken(); !errors.As(err, &refused) {
		t.Fatalf("%v", err)
	}
	standIn(t, true, func(context.Context, ...string) ([]byte, error) {
		return nil, exec.Command("false").Run() // an *exec.ExitError
	})
	var unknown *usage.Error
	if _, err := ReadToken(); !errors.As(err, &unknown) || !strings.Contains(err.Error(), "gh auth login") {
		t.Fatalf("%v", err)
	}
}

func TestAStalledGhIsOnlyUnknownForNowNotAHang(t *testing.T) {
	standIn(t, true, func(ctx context.Context, _ ...string) ([]byte, error) {
		<-ctx.Done()
		return nil, ctx.Err()
	})
	was := ghTimeout
	ghTimeout = 10 * time.Millisecond
	t.Cleanup(func() { ghTimeout = was })
	var unknown *usage.Error
	if _, err := ReadToken(); !errors.As(err, &unknown) {
		t.Fatalf("%v", err)
	}
}

func TestTheRequestCarriesTheTokenAndTheAnswerIsParsed(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "token gho_abc" || r.Header.Get("User-Agent") != "herdrkeys" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Write([]byte(response))
	}))
	defer server.Close()
	was := URL
	URL = server.URL
	t.Cleanup(func() { URL = was })
	standIn(t, true, func(context.Context, ...string) ([]byte, error) { return []byte("gho_abc"), nil })
	u, err := Current()
	if err != nil || u.Gauges[0].Label != "MONTH" {
		t.Fatalf("%+v %v", u, err)
	}
}

func TestA429IsRateLimitedAndARefusedTokenSaysToLogInAgain(t *testing.T) {
	status := http.StatusTooManyRequests
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(status) }))
	defer server.Close()
	was := URL
	URL = server.URL
	t.Cleanup(func() { URL = was })
	if _, err := Fetch("gho_abc"); !errors.Is(err, usage.ErrRateLimited) {
		t.Fatalf("%v", err)
	}
	status = http.StatusUnauthorized
	if _, err := Fetch("gho_abc"); err == nil || !strings.Contains(err.Error(), "gh auth login") {
		t.Fatalf("%v", err)
	}
}
