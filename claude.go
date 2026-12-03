package main

import (
	"context"
	"encoding/json"
	"time"
)

func (c *collector) fetchClaude(ctx context.Context, a credential, at int64) ([]point, error) {
	var usage map[string]json.RawMessage
	headers := map[string]string{"anthropic-beta": "oauth-2025-04-20"}
	if err := c.fetchUsage(ctx, a.Index, "Claude", claudeUsageURL, headers, &usage); err != nil {
		return nil, err
	}
	windows := []struct {
		key, label string
		seconds    int64
	}{
		{"five_hour", "常规额度 · 5 小时", 18000},
		{"seven_day", "常规额度 · 7 天", 604800},
		{"seven_day_opus", "Opus · 7 天", 604800},
		{"seven_day_sonnet", "Sonnet · 7 天", 604800},
		{"seven_day_oauth_apps", "OAuth 应用 · 7 天", 604800},
		{"seven_day_cowork", "Cowork · 7 天", 604800},
	}
	points := make([]point, 0, len(windows))
	for _, w := range windows {
		var raw struct {
			Used  *float64 `json:"utilization"`
			Reset string   `json:"resets_at"`
		}
		if json.Unmarshal(usage[w.key], &raw) != nil || raw.Used == nil || *raw.Used < 0 || *raw.Used > 100 {
			continue
		}
		var reset int64
		if t, err := time.Parse(time.RFC3339Nano, raw.Reset); err == nil {
			reset = t.Unix()
		}
		points = append(points, point{Key: w.key, Label: w.label, Used: *raw.Used, Reset: reset, Seconds: w.seconds, At: at})
	}
	return points, nil
}
