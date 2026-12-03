package main

import (
	"context"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
)

const pluginID = "cpa-quota-history"
const route = "/v0/management/" + pluginID
const pageRoute = "/v0/resource/plugins/" + pluginID + "/dashboard"
const historyPath = "plugins/" + pluginID + "-data/history.sqlite3"
const legacyHistoryPath = "plugins/cpa-codex-quota-history-data/history.sqlite3"

//go:embed dashboard.html
var dashboard []byte

var service struct {
	sync.RWMutex
	c          *collector
	cancel     context.CancelFunc
	done       chan struct{}
	setupError string
}

func start() {
	service.Lock()
	defer service.Unlock()
	if service.c != nil {
		return
	}
	base := os.Getenv("CPA_QUOTA_LOCAL_URL")
	if base == "" {
		base = "http://127.0.0.1:8317"
	}
	key := os.Getenv("CPA_QUOTA_MANAGEMENT_KEY")
	if key == "" {
		key = os.Getenv("MANAGEMENT_PASSWORD")
	}
	path := os.Getenv("CPA_QUOTA_HISTORY_DB")
	if path == "" {
		path = defaultHistoryPath()
	}
	interval := defaultInterval
	if t, e := strconv.Atoi(os.Getenv("CPA_QUOTA_INTERVAL_SECONDS")); e == nil && t >= 300 && t <= 86400 {
		interval = time.Duration(t) * time.Second
	}
	c, e := newCollector(base, key, path, interval)
	if e != nil {
		service.setupError = e.Error()
		return
	}
	service.setupError = ""
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	service.c, service.cancel, service.done = c, cancel, done
	go func() {
		defer close(done)
		defer c.client.CloseIdleConnections()
		defer c.db.Close()
		// Let CPA start listening before the first background collection.
		timer := time.NewTimer(3 * time.Second)
		defer timer.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-timer.C:
				child, finish := context.WithTimeout(ctx, 2*time.Minute)
				c.cycle(child)
				finish()
				timer.Reset(c.interval)
			}
		}
	}()
}

func defaultHistoryPath() string {
	if _, err := os.Stat(historyPath); !os.IsNotExist(err) {
		return historyPath
	}
	if _, err := os.Stat(legacyHistoryPath); !os.IsNotExist(err) {
		return legacyHistoryPath
	}
	return historyPath
}

func halt() {
	service.Lock()
	defer service.Unlock()
	if service.cancel != nil {
		service.cancel()
		<-service.done
	}
	service.c, service.cancel, service.done = nil, nil, nil
}

type httpResponse struct {
	StatusCode int
	Headers    http.Header
	Body       []byte
}

func response(status int, mime string, p []byte) httpResponse {
	return httpResponse{status, http.Header{
		"Content-Type": {mime}, "Cache-Control": {"no-store"}, "X-Content-Type-Options": {"nosniff"}, "Referrer-Policy": {"no-referrer"},
		"Content-Security-Policy": {"default-src 'none'; script-src 'unsafe-inline'; style-src 'unsafe-inline'; connect-src 'self'; base-uri 'none'; form-action 'none'; frame-ancestors 'self'"},
	}, p}
}
func answer(status int, data any) httpResponse {
	p, e := json.Marshal(data)
	if e != nil {
		return response(500, "application/json", []byte(`{"error":"encode failed"}`))
	}
	return response(status, "application/json; charset=utf-8", p)
}
func dispatch(method string, raw []byte) (any, error) {
	switch method {
	case "plugin.register", "plugin.reconfigure":
		return map[string]any{"schema_version": 6, "metadata": map[string]string{"Name": pluginID, "Version": "0.1.0", "Author": "onewesong", "GitHubRepository": "https://github.com/onewesong/cpa-quota-history"}, "capabilities": map[string]bool{"management_api": true}}, nil
	case "plugin.quiesce", "plugin.shutdown":
		halt()
		return nil, nil
	case "management.register":
		start()
		return map[string]any{
			"routes":    []map[string]string{{"Method": "GET", "Path": route + "/status"}, {"Method": "GET", "Path": route + "/history"}},
			"resources": []map[string]string{{"Path": "/dashboard", "Menu": "CPA 额度历史", "Description": "查看 Codex 和 Claude 账号的额度快照和历史走势"}},
		}, nil
	case "management.handle":
		var req struct {
			Method, Path string
			Query        url.Values
		}
		if e := json.Unmarshal(raw, &req); e != nil {
			return nil, errors.New("无效的管理请求")
		}
		if req.Method != "GET" {
			return answer(405, map[string]string{"error": "method not allowed"}), nil
		}
		switch req.Path {
		case pageRoute:
			// The resource route is public. Only static HTML is ever returned here.
			return response(200, "text/html; charset=utf-8", dashboard), nil
		case route + "/status", route + "/history":
			service.RLock()
			defer service.RUnlock()
			c := service.c
			if c == nil {
				return answer(503, map[string]string{"error": service.setupError}), nil
			}
			if req.Path == route+"/status" {
				s, e := c.snapshot()
				if e != nil {
					return answer(500, map[string]string{"error": "无法读取历史数据库"}), nil
				}
				return answer(200, s), nil
			}
			id := req.Query.Get("id")
			if b, e := hex.DecodeString(id); e != nil || len(b) != 12 {
				return answer(400, map[string]string{"error": "无效的凭证 ID"}), nil
			}
			days, dErr := strconv.Atoi(req.Query.Get("days"))
			if dErr != nil || days < 1 || days > int(retention.Hours()/24) {
				return answer(400, map[string]string{"error": "历史范围必须为 1–90 天"}), nil
			}
			pts, e := c.history(strings.ToLower(id), time.Now().Add(-time.Duration(days)*24*time.Hour).Unix())
			if e != nil {
				return answer(500, map[string]string{"error": "无法读取历史数据库"}), nil
			}
			return answer(200, pts), nil
		default:
			return answer(404, map[string]string{"error": "not found"}), nil
		}
	default:
		return nil, errors.New("unknown method")
	}
}
