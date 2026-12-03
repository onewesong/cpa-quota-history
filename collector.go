package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	_ "modernc.org/sqlite"
)

const usageURL = "https://chatgpt.com/backend-api/wham/usage"
const claudeUsageURL = "https://api.anthropic.com/api/oauth/usage"
const defaultInterval = 5 * time.Minute
const retention = 90 * 24 * time.Hour

type rawWindow struct {
	Used    *float64 `json:"used_percent"`
	Reset   int64    `json:"reset_at"`
	Seconds int64    `json:"limit_window_seconds"`
}
type rawLimit struct {
	Primary   *rawWindow `json:"primary_window"`
	Secondary *rawWindow `json:"secondary_window"`
	Allowed   *bool      `json:"allowed"`
	Reached   *bool      `json:"limit_reached"`
}
type rawUsage struct {
	Account string   `json:"account_id"`
	Plan    string   `json:"plan_type"`
	Main    rawLimit `json:"rate_limit"`
	Extra   []struct {
		Name    string   `json:"limit_name"`
		Feature string   `json:"metered_feature"`
		Limit   rawLimit `json:"rate_limit"`
	} `json:"additional_rate_limits"`
}
type credential struct {
	Index    string `json:"auth_index"`
	Provider string `json:"provider"`
	Type     string `json:"type"`
	Kind     string `json:"account_type"`
	Name     string `json:"name"`
	Email    string `json:"email"`
	Project  string `json:"project_id"`
	Disabled bool   `json:"disabled"`
	Runtime  bool   `json:"runtime_only"`
	Claims   struct {
		Account string `json:"chatgpt_account_id"`
	} `json:"id_token"`
}

func (c credential) provider() string {
	if c.Provider != "" {
		return strings.ToLower(c.Provider)
	}
	return strings.ToLower(c.Type)
}

func (c credential) id() string {
	// Credential and workspace must both match. Never merge different members on workspace ID alone.
	identity := c.Index + "\x00" + c.Claims.Account
	if c.provider() == "claude" {
		identity = "claude\x00" + c.Index
	}
	sum := sha256.Sum256([]byte(identity))
	return hex.EncodeToString(sum[:12])
}

func (c credential) label() string {
	// Match the CPA Auth Files card. Only read the fields it uses for the display identity.
	if email := strings.TrimSpace(c.Email); email != "" {
		return email
	}
	if project := strings.TrimSpace(c.Project); project != "" {
		return project
	}
	if file := strings.TrimSpace(c.Name); file != "" {
		if len(file) > len(".json") && strings.EqualFold(file[len(file)-len(".json"):], ".json") {
			return file[:len(file)-len(".json")]
		}
		return file
	}
	name := "Codex"
	if c.provider() == "claude" {
		name = "Claude"
	}
	return name + " · " + c.id()[:8]
}

type point struct {
	Key     string  `json:"key"`
	Label   string  `json:"label"`
	Used    float64 `json:"used"`
	Reset   int64   `json:"reset"`
	Seconds int64   `json:"seconds"`
	At      int64   `json:"at"`
	Allowed *bool   `json:"allowed"`
	Reached *bool   `json:"reached"`
}
type account struct {
	ID       string  `json:"id"`
	Index    string  `json:"auth_index"`
	Provider string  `json:"provider"`
	Label    string  `json:"label"`
	Plan     string  `json:"plan"`
	Checked  int64   `json:"checked"`
	Success  int64   `json:"success"`
	Issue    string  `json:"issue"`
	Current  []point `json:"current"`
}
type snapshot struct {
	CompletedRuns uint64    `json:"completed_runs"`
	Accounts      []account `json:"accounts"`
	Error         string    `json:"error,omitempty"`
	Running       bool      `json:"running"`
	Interval      int       `json:"interval"`
}

func quotaPoints(u rawUsage, at int64) []point {
	pts := []point{}
	seen := map[string]bool{}
	add := func(group, title string, l rawLimit) {
		for i, w := range []*rawWindow{l.Primary, l.Secondary} {
			if w == nil || w.Used == nil || *w.Used < 0 || *w.Used > 100 {
				continue
			}
			key := group + ":" + strconv.Itoa(i) + ":" + strconv.FormatInt(w.Seconds, 10)
			if seen[key] {
				continue
			}
			seen[key] = true
			window := map[int64]string{18000: "5 小时", 604800: "7 天"}[w.Seconds]
			if window == "" {
				if i == 0 {
					window = "主窗口"
				} else {
					window = "次窗口"
				}
			}
			pts = append(pts, point{Key: key, Label: title + " · " + window, Used: *w.Used, Reset: w.Reset, Seconds: w.Seconds, Allowed: l.Allowed, Reached: l.Reached, At: at})
		}
	}
	add("main", "常规额度", u.Main)
	for _, x := range u.Extra {
		label := strings.TrimSpace(x.Name)
		if label == "" {
			label = strings.TrimSpace(x.Feature)
		}
		if label == "" {
			continue
		}
		identity, _ := json.Marshal([2]string{x.Name, x.Feature})
		add("extra:"+string(identity), label, x.Limit)
	}
	return pts
}

var errManagementAuth = errors.New("采集管理密钥无效或本地管理访问受限；为避免触发锁定，后台已停止重试，请修正后重启")

type collector struct {
	base, key string
	client    *http.Client
	db        *sql.DB
	interval  time.Duration
	mu        sync.RWMutex
	errorText string
	running   bool
	completed uint64
	wake      chan struct{}
	blocked   bool
}

func newCollector(base, key, path string, interval time.Duration) (*collector, error) {
	u, e := url.Parse(base)
	if e != nil || u.Scheme != "http" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") {
		return nil, errors.New("采集地址必须是本机 HTTP 地址")
	}
	ip := net.ParseIP(u.Hostname())
	if ip == nil || !ip.IsLoopback() {
		return nil, errors.New("采集地址只允许回环 IP")
	}
	if e = os.MkdirAll(filepath.Dir(path), 0700); e != nil {
		return nil, errors.New("无法创建历史目录")
	}
	f, e := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0600)
	if e != nil {
		return nil, errors.New("无法打开历史数据库")
	}
	e = f.Chmod(0600)
	f.Close()
	if e != nil {
		return nil, errors.New("无法限制历史数据库权限")
	}
	db, e := sql.Open("sqlite", path)
	if e != nil {
		return nil, errors.New("无法初始化 SQLite")
	}
	db.SetMaxOpenConns(1)
	_, e = db.Exec(`PRAGMA busy_timeout=5000;
 CREATE TABLE IF NOT EXISTS accounts(id TEXT PRIMARY KEY, info BLOB NOT NULL);
 CREATE TABLE IF NOT EXISTS points(id TEXT NOT NULL, series TEXT NOT NULL, at INTEGER NOT NULL, data BLOB NOT NULL, PRIMARY KEY(id,series,at));
 CREATE INDEX IF NOT EXISTS points_timeline ON points(id,at);`)
	if e != nil {
		db.Close()
		return nil, errors.New("无法初始化历史表")
	}
	return &collector{base: strings.TrimSuffix(base, "/"), key: key, db: db, interval: interval, wake: make(chan struct{}, 1), client: &http.Client{
		Timeout:       12 * time.Second,
		Transport:     &http.Transport{Proxy: nil, DialContext: (&net.Dialer{Timeout: 3 * time.Second}).DialContext, MaxIdleConnsPerHost: 4},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}, nil
}

func (c *collector) api(ctx context.Context, method, path string, payload any, out any) error {
	var body io.Reader
	if payload != nil {
		b, e := json.Marshal(payload)
		if e != nil {
			return e
		}
		body = bytes.NewReader(b)
	}
	req, e := http.NewRequestWithContext(ctx, method, c.base+"/v8/management"+path, body)
	if e != nil {
		return errors.New("无法构造管理请求")
	}
	req.Header.Set("Authorization", "Bearer "+c.key)
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, e := c.client.Do(req)
	if e != nil {
		return errors.New("本地 CPA 管理接口未响应")
	}
	defer resp.Body.Close()
	if resp.StatusCode == 401 || resp.StatusCode == 403 {
		return errManagementAuth
	}
	if resp.StatusCode != 200 {
		return fmt.Errorf("CPA 管理接口 HTTP %d", resp.StatusCode)
	}
	const maxBody = 8 << 20
	b, e := io.ReadAll(io.LimitReader(resp.Body, maxBody+1))
	if e != nil || len(b) > maxBody || json.Unmarshal(b, out) != nil {
		return errors.New("CPA 管理接口返回无效数据")
	}
	return nil
}
func (c *collector) list(ctx context.Context) ([]credential, error) {
	var result []credential
	seen := map[string]bool{}
	for i := 1; i <= 100; i++ {
		var reply struct {
			Files []credential `json:"files"`
			More  bool         `json:"has_more"`
		}
		if e := c.api(ctx, "GET", fmt.Sprintf("/credentials?page=%d&page_size=100", i), nil, &reply); e != nil {
			return nil, e
		}
		for _, a := range reply.Files {
			p := a.provider()
			if (p != "codex" && p != "claude") || a.Runtime || a.Index == "" || !strings.EqualFold(a.Kind, "oauth") {
				continue
			}
			key := p + "\x00" + a.Index
			if !seen[key] {
				result = append(result, a)
				seen[key] = true
			}
		}
		if !reply.More {
			return result, nil
		}
	}
	return nil, errors.New("凭证分页超过采集上限")
}

func (c *collector) fetch(ctx context.Context, a credential, at int64) ([]point, string, error) {
	if a.provider() == "claude" {
		pts, err := c.fetchClaude(ctx, a, at)
		return pts, "", err
	}
	var u rawUsage
	if a.Claims.Account == "" {
		return nil, "", errors.New("凭证缺少上游账号标识，未查询")
	}
	if err := c.fetchUsage(ctx, a.Index, "Codex", usageURL, map[string]string{"ChatGPT-Account-Id": a.Claims.Account}, &u); err != nil {
		return nil, "", err
	}
	if u.Account != "" && u.Account != a.Claims.Account {
		return nil, "", errors.New("额度响应账号标识不一致，已丢弃")
	}
	return quotaPoints(u, at), u.Plan, nil
}

func (c *collector) fetchUsage(ctx context.Context, index, provider, target string, headers map[string]string, usage any) error {
	headers["Authorization"] = "Bearer $TOKEN$"
	headers["Accept"] = "application/json"
	payload := map[string]any{"auth_index": index, "method": "GET", "url": target, "header": headers}
	var result struct {
		Status int    `json:"status_code"`
		Body   string `json:"body"`
	}
	if e := c.api(ctx, "POST", "/requests/api-call", payload, &result); e != nil {
		return e
	}
	if result.Status != 200 {
		return fmt.Errorf("%s 额度接口 HTTP %d", provider, result.Status)
	}
	if json.Unmarshal([]byte(result.Body), usage) != nil {
		return fmt.Errorf("无法解析 %s 额度响应", provider)
	}
	return nil
}
func equalBool(a, b *bool) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}
func same(a, b point) bool {
	return a.Used == b.Used && a.Label == b.Label && a.Seconds == b.Seconds && equalBool(a.Allowed, b.Allowed) && equalBool(a.Reached, b.Reached) &&
		(a.Reset == b.Reset || (a.Used == 0 && b.Used == 0))
}
func (c *collector) save(a account, pts []point) error {
	tx, e := c.db.Begin()
	if e != nil {
		return e
	}
	defer tx.Rollback()
	var b []byte
	e = tx.QueryRow("SELECT info FROM accounts WHERE id=?", a.ID).Scan(&b)
	var prev account
	if e == nil {
		if e = json.Unmarshal(b, &prev); e != nil {
			return e
		}
	} else if !errors.Is(e, sql.ErrNoRows) {
		return e
	}
	a.Current = prev.Current
	if a.Plan == "" {
		a.Plan = prev.Plan
	}
	a.Success = prev.Success
	if a.Issue == "" && len(pts) > 0 {
		a.Current = pts
		a.Success = a.Checked
	}
	for _, p := range pts {
		var v []byte
		e = tx.QueryRow("SELECT data FROM points WHERE id=? AND series=? ORDER BY at DESC LIMIT 1", a.ID, p.Key).Scan(&v)
		if e == nil {
			var previous point
			if e = json.Unmarshal(v, &previous); e != nil {
				return e
			}
			if prev.Issue == "" && same(previous, p) {
				continue
			}
		} else if !errors.Is(e, sql.ErrNoRows) {
			return e
		}
		b, _ := json.Marshal(p)
		if _, e = tx.Exec("INSERT OR REPLACE INTO points VALUES(?,?,?,?)", a.ID, p.Key, p.At, b); e != nil {
			return e
		}
	}
	b, _ = json.Marshal(a)
	if _, e = tx.Exec("INSERT OR REPLACE INTO accounts VALUES(?,?)", a.ID, b); e != nil {
		return e
	}
	return tx.Commit()
}

func (c *collector) requestCollection() uint64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.running {
		select {
		case c.wake <- struct{}{}:
		default:
		}
	}
	return c.completed + 1
}

func (c *collector) collect(ctx context.Context) {
	c.mu.Lock()
	c.running = true
	// A manual request and the timer can become ready together.
	select {
	case <-c.wake:
	default:
	}
	c.mu.Unlock()

	child, cancel := context.WithTimeout(ctx, 2*time.Minute)
	c.cycle(child)
	cancel()

	c.mu.Lock()
	c.completed++
	c.running = false
	c.mu.Unlock()
}

func (c *collector) setError(e string) {
	c.mu.Lock()
	c.errorText = e
	c.mu.Unlock()
}
func (c *collector) cycle(ctx context.Context) {
	if c.blocked {
		return
	}
	c.setError("")
	if c.key == "" {
		c.setError("未设置采集管理密钥。请按 README 配置环境变量。")
		return
	}
	files, e := c.list(ctx)
	if e != nil {
		if errors.Is(e, errManagementAuth) {
			c.blocked = true
		}
		c.setError(e.Error())
		return
	}
	now := time.Now().Unix()
	present := map[string]bool{}
	for _, f := range files {
		present[f.id()] = true
	}
	if s, e := c.snapshot(); e == nil {
		for _, a := range s.Accounts {
			if !present[a.ID] && a.Issue != "凭证已不在当前实例" {
				a.Issue = "凭证已不在当前实例"
				a.Checked = now
				if e = c.save(a, nil); e != nil {
					c.setError("历史数据库写入失败")
				}
			}
		}
	}
	jobs := make(chan credential)
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			for f := range jobs {
				a := account{ID: f.id(), Index: f.Index, Provider: f.provider(), Label: f.label(), Checked: time.Now().Unix()}
				var pts []point
				if f.Disabled {
					a.Issue = "凭证已停用，未查询"
				} else {
					var err error
					pts, a.Plan, err = c.fetch(ctx, f, a.Checked)
					if err != nil {
						if ctx.Err() != nil {
							continue
						}
						a.Issue = err.Error()
					} else if len(pts) == 0 {
						a.Issue = "上游未返回可识别的额度窗口"
					}
				}
				if e := c.save(a, pts); e != nil {
					c.setError("历史数据库写入失败")
				}
			}
		})
	}
send:
	for _, f := range files {
		select {
		case jobs <- f:
		case <-ctx.Done():
			break send
		}
	}
	close(jobs)
	wg.Wait()
	_, e = c.db.Exec("DELETE FROM points WHERE at < ?", now-int64(retention.Seconds()))
	if e != nil {
		c.setError("历史保留清理失败")
	}
	if ctx.Err() != nil {
		c.setError("采集超时或已停止，部分账号可能未刷新")
	}
}
func (c *collector) snapshot() (snapshot, error) {
	c.mu.RLock()
	s := snapshot{Accounts: []account{}, Error: c.errorText, Running: c.running, Interval: int(c.interval.Seconds()), CompletedRuns: c.completed}
	c.mu.RUnlock()
	rs, e := c.db.Query("SELECT info FROM accounts ORDER BY id")
	if e != nil {
		return s, e
	}
	defer rs.Close()
	for rs.Next() {
		var b []byte
		var a account
		if e = rs.Scan(&b); e != nil {
			return s, e
		}
		if e = json.Unmarshal(b, &a); e != nil {
			return s, e
		}
		s.Accounts = append(s.Accounts, a)
	}
	return s, rs.Err()
}
func (c *collector) history(id string, cutoff int64) ([]point, error) {
	rows, e := c.db.Query(`SELECT data FROM points WHERE id=? AND
 (at>=? OR at=(SELECT MAX(p.at) FROM points p WHERE p.id=points.id AND p.series=points.series AND p.at<?))
 ORDER BY at,series`, id, cutoff, cutoff)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	result := []point{}
	for rows.Next() {
		var b []byte
		var p point
		if e = rows.Scan(&b); e != nil {
			return nil, e
		}
		if e = json.Unmarshal(b, &p); e != nil {
			return nil, e
		}
		result = append(result, p)
	}
	return result, rows.Err()
}
