package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestCollectTwoCredentialsAndIsolateFailures(t *testing.T) {
	var cycle atomic.Int32
	mux := http.NewServeMux()
	mux.HandleFunc("/v8/management/credentials", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer synthetic-only" {
			t.Error("missing management key")
		}
		payload := `{"files":[{"auth_index":"A","provider":"codex","account_type":"oauth","id_token":{"chatgpt_account_id":"X"},"name":"codex-work.json","email":"original@example.test"},{"auth_index":"B","provider":"codex","account_type":"oauth","id_token":{"chatgpt_account_id":"Y"},"name":"codex-other.JSON"},{"auth_index":"C","type":"Claude","account_type":"oauth","project_id":"project-1","name":"claude.json"},{"auth_index":"ignored","provider":"claude","account_type":"api_key"}]}`
		if cycle.Load() > 0 {
			payload = strings.Replace(payload, "original@example.test", "renamed@example.test", 1)
		}
		w.Write([]byte(payload))
	})
	mux.HandleFunc("/v8/management/requests/api-call", func(w http.ResponseWriter, r *http.Request) {
		var p struct {
			Index       string `json:"auth_index"`
			Method, URL string
			Header      map[string]string
		}
		if json.NewDecoder(r.Body).Decode(&p) != nil {
			t.Error("bad payload")
			w.WriteHeader(400)
			return
		}
		if p.Index == "C" {
			if p.Method != "GET" || p.URL != claudeUsageURL || p.Header["Authorization"] != "Bearer $TOKEN$" || p.Header["anthropic-beta"] == "" || p.Header["ChatGPT-Account-Id"] != "" {
				t.Error("unexpected Claude request")
			}
			body := `{"five_hour":{"utilization":25.5,"resets_at":"2026-12-03T09:15:00.123Z"},"seven_day":null,"seven_day_opus":{"utilization":0},"seven_day_sonnet":{"utilization":101},"extra_usage":{"utilization":28}}`
			json.NewEncoder(w).Encode(map[string]any{"status_code": 200, "body": body})
			return
		}
		target := map[string]string{"A": "X", "B": "Y"}[p.Index]
		if target == "" || p.Method != "GET" || p.URL != usageURL || p.Header["Authorization"] != "Bearer $TOKEN$" || p.Header["ChatGPT-Account-Id"] != target {
			t.Error("unexpected request")
		}
		if p.Index == "B" && cycle.Load() > 0 {
			json.NewEncoder(w).Encode(map[string]any{"status_code": 429, "body": "not a sample"})
			return
		}
		used := 42
		if p.Index == "B" {
			used = 76
		}
		b, _ := json.Marshal(map[string]any{"account_id": target, "plan_type": "pro", "rate_limit": map[string]any{"secondary_window": map[string]any{"used_percent": used, "reset_at": 1700500000, "limit_window_seconds": 604800}}})
		json.NewEncoder(w).Encode(map[string]any{"status_code": 200, "body": string(b)})
	})
	h := httptest.NewServer(mux)
	defer h.Close()
	path := filepath.Join(t.TempDir(), "data", "test.sqlite")
	c, err := newCollector(h.URL, "synthetic-only", path, defaultInterval)
	if err != nil {
		t.Fatal(err)
	}
	c.cycle(t.Context())
	cycle.Store(1)
	c.cycle(t.Context())
	c.db.Close()
	c, err = newCollector(h.URL, "synthetic-only", path, defaultInterval)
	if err != nil {
		t.Fatal(err)
	}
	defer c.db.Close()
	s, err := c.snapshot()
	if err != nil || len(s.Accounts) != 3 {
		t.Fatalf("snapshot: %+v %v", s, err)
	}
	for _, a := range s.Accounts {
		if want := map[string]string{"A": "renamed@example.test", "B": "codex-other", "C": "project-1"}[a.Index]; a.Label != want {
			t.Fatalf("account %s: label = %q, want %q", a.Index, a.Label, want)
		}
		p, e := c.history(a.ID, time.Now().Add(-24*time.Hour).Unix())
		if a.Index == "C" {
			reset := time.Date(2026, 12, 3, 9, 15, 0, 0, time.UTC).Unix()
			if e != nil || a.Provider != "claude" || a.Issue != "" || len(p) != 2 || p[0].Key != "five_hour" || p[0].Used != 25.5 || p[0].Reset != reset || p[1].Key != "seven_day_opus" || p[1].Used != 0 || p[1].Reset != 0 {
				t.Fatalf("bad Claude history: %+v %+v %v", a, p, e)
			}
			continue
		}
		if e != nil || len(p) != 1 || p[0].Seconds != 604800 || a.Plan != "pro" {
			t.Fatalf("bad history: %+v %+v %v", a, p, e)
		}
		expected, issue := 42, ""
		if a.Index == "B" {
			expected, issue = 76, "Codex 额度接口 HTTP 429"
		}
		if p[0].Used != float64(expected) || a.Issue != issue || len(a.Current) != 1 || a.Current[0].Used != p[0].Used {
			t.Fatalf("bad attribution: %+v %+v", a, p)
		}
	}
}

func TestInvalidAndUnknownWindow(t *testing.T) {
	var u rawUsage
	json.Unmarshal([]byte(`{"rate_limit":{"primary_window":{"reset_at":123,"limit_window_seconds":18000},"secondary_window":{"used_percent":101}},"additional_rate_limits":[{"limit_name":"Code review","metered_feature":"review","rate_limit":{"primary_window":{"used_percent":0,"limit_window_seconds":604800}}}]}`), &u)
	p := quotaPoints(u, 42)
	if len(p) != 1 || p[0].Used != 0 || p[0].Label != "Code review · 7 天" {
		t.Fatalf("%+v", p)
	}
}
func TestPersistChangesAndStableHistory(t *testing.T) {
	c, e := newCollector("http://127.0.0.1:8317", "test", filepath.Join(t.TempDir(), "h.db"), defaultInterval)
	if e != nil {
		t.Fatal(e)
	}
	defer c.db.Close()
	a := account{ID: "fixture", Plan: "pro"}
	for i, used := range []float64{60, 60, 0, 0, 17} {
		at := int64(100 + i)
		a.Checked = at
		reset := int64(999)
		if i == 2 {
			reset = 1234
		}
		if i == 3 {
			reset = 1235
		}
		if e = c.save(a, []point{{Key: "weekly", Used: used, At: at, Reset: reset}}); e != nil {
			t.Fatal(e)
		}
	}
	p, e := c.history(a.ID, 103)
	if e != nil || len(p) != 2 || p[0].At != 102 || p[1].At != 104 {
		t.Fatalf("%+v %v", p, e)
	}
}
func TestManualRefreshTriggersOneCollection(t *testing.T) {
	started := make(chan struct{}, 2)
	release := make(chan struct{})
	host := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v8/management/credentials" {
			t.Errorf("unexpected collection route: %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
			return
		}
		started <- struct{}{}
		select {
		case <-release:
			w.Write([]byte(`{"files":[]}`))
		case <-r.Context().Done():
		}
	}))
	t.Cleanup(host.Close)
	t.Setenv("CPA_QUOTA_LOCAL_URL", host.URL)
	t.Setenv("CPA_QUOTA_MANAGEMENT_KEY", "synthetic-only")
	t.Setenv("CPA_QUOTA_HISTORY_DB", filepath.Join(t.TempDir(), "history.sqlite3"))
	start()
	t.Cleanup(halt)

	refresh := func(method string) httpResponse {
		t.Helper()
		b, _ := json.Marshal(map[string]string{"Method": method, "Path": route + "/refresh"})
		result, err := dispatch("management.handle", b)
		if err != nil {
			t.Fatal(err)
		}
		return result.(httpResponse)
	}
	assertAccepted := func(r httpResponse) {
		t.Helper()
		var body struct {
			TargetRun uint64 `json:"target_run"`
		}
		if err := json.Unmarshal(r.Body, &body); err != nil || r.StatusCode != http.StatusAccepted || body.TargetRun != 1 {
			t.Fatalf("refresh response: %d %s", r.StatusCode, r.Body)
		}
	}
	if r := refresh("GET"); r.StatusCode != http.StatusMethodNotAllowed {
		t.Fatalf("GET refresh returned %d", r.StatusCode)
	}
	assertAccepted(refresh("POST"))
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("refresh did not wake the background collector")
	}
	assertAccepted(refresh("POST"))
	close(release)

	deadline := time.Now().Add(time.Second)
	for {
		s, err := service.c.snapshot()
		if err != nil {
			t.Fatal(err)
		}
		if s.CompletedRuns == 1 && !s.Running {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("collection did not finish: %+v", s)
		}
		time.Sleep(5 * time.Millisecond)
	}
	select {
	case <-started:
		t.Fatal("concurrent refresh started another collection")
	case <-time.After(30 * time.Millisecond):
	}
}

func TestManagementResourceSeparation(t *testing.T) {
	b, _ := json.Marshal(map[string]any{"Method": "GET", "Path": pageRoute})
	r, e := dispatch("management.handle", b)
	if e != nil || r.(httpResponse).StatusCode != 200 {
		t.Fatal(r, e)
	}
	b, _ = json.Marshal(map[string]any{"Method": "GET", "Path": "/v0/resource/plugins/" + pluginID + "/history"})
	r, e = dispatch("management.handle", b)
	if e != nil || r.(httpResponse).StatusCode != 404 {
		t.Fatal(r, e)
	}
}
func TestExternalManagementHostRejected(t *testing.T) {
	if _, e := newCollector("http://127.example.net:8317", "test", "unused", defaultInterval); e == nil {
		t.Fatal("accepted external host")
	}
}
