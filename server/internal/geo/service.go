package geo

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

// Options 是定位服务的构造参数。
type Options struct {
	Endpoints  []string      // 端点模板列表，按顺序尝试；{ip} 会被替换
	Endpoint   string        // 单个端点（兼容旧配置），优先于 Endpoints
	Timeout    time.Duration // 单次查询超时
	TTL        time.Duration // 成功结果缓存时长
	FailureTTL time.Duration // 失败结果缓存时长，避免连续打限流的上游
	Fallback   Location      // 私网或查询失败时的兜底位置
}

// DefaultEndpoints 是默认的免费定位服务（按顺序兜底），都不需要 Key。
// ipinfo 作主源：它的限流阈值更宽松；ipapi.co 作为备用。
var DefaultEndpoints = []string{
	"https://ipinfo.io/{ip}/json",
	"https://ipapi.co/{ip}/json/",
}

// Service 把 IP 解析成地理位置，带进程内缓存与超时保护。
type Service struct {
	mu         sync.Mutex
	cache      map[string]cacheEntry
	endpoints  []string
	timeout    time.Duration
	ttl        time.Duration
	failureTTL time.Duration
	fallback   Location
	client     *http.Client
}

// NewService 创建定位服务。
func NewService(opts Options) *Service {
	endpoints := make([]string, 0, len(opts.Endpoints)+1)
	for _, item := range opts.Endpoints {
		if trimmed := strings.TrimSpace(item); trimmed != "" {
			endpoints = append(endpoints, trimmed)
		}
	}
	if single := strings.TrimSpace(opts.Endpoint); single != "" {
		endpoints = []string{single}
	}
	if len(endpoints) == 0 {
		endpoints = DefaultEndpoints
	}
	timeout := opts.Timeout
	if timeout <= 0 {
		timeout = 2 * time.Second
	}
	ttl := opts.TTL
	if ttl <= 0 {
		ttl = 12 * time.Hour
	}
	failureTTL := opts.FailureTTL
	if failureTTL <= 0 {
		failureTTL = 5 * time.Minute
	}
	return &Service{
		cache:      make(map[string]cacheEntry),
		endpoints:  endpoints,
		timeout:    timeout,
		ttl:        ttl,
		failureTTL: failureTTL,
		fallback:   opts.Fallback,
		client:     &http.Client{Timeout: timeout},
	}
}

// Fallback 返回兜底位置。
func (s *Service) Fallback() Location { return s.fallback }

// IsPublicIP 判断 IP 是否是值得查询的公网地址。
// 本机、私网、链路本地地址一律不查，直接走兜底。
func IsPublicIP(raw string) net.IP {
	ip := net.ParseIP(strings.TrimSpace(raw))
	if ip == nil || ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsUnspecified() {
		return nil
	}
	return ip
}

// Lookup 解析 IP 对应的位置；私网、查询失败或超时时返回兜底位置。
// 返回值第二项表示是否命中了真实定位（而不是兜底）。
//
// 移动网络 IP 常被各库定位到不同城市（同一 IP 可能被标成杭州/温州/绍兴），
// 因此这里并发查询多个源并做一致性判断：城市票数过半才采用，否则只保留省份。
func (s *Service) Lookup(ctx context.Context, rawIP string) (Location, bool) {
	ip := IsPublicIP(rawIP)
	if ip == nil {
		return s.fallback, false
	}
	key := ip.String()
	if location, ok, cached := s.cached(key); cached {
		return location, ok
	}
	results := s.queryAll(ctx, key)
	if len(results) == 0 {
		// 全部端点失败：短暂缓存失败，避免下一批请求继续打限流的上游
		s.store(key, Location{}, true)
		return s.fallback, false
	}
	location := consensus(results)
	s.store(key, location, false)
	return location, true
}

// queryAll 并发查询全部端点，收集成功的结果。
func (s *Service) queryAll(ctx context.Context, ip string) []Location {
	type outcome struct {
		location Location
		ok       bool
	}
	ch := make(chan outcome, len(s.endpoints))
	for _, endpoint := range s.endpoints {
		go func(endpoint string) {
			location, ok := s.query(ctx, endpoint, ip)
			ch <- outcome{location: location, ok: ok}
		}(endpoint)
	}
	results := make([]Location, 0, len(s.endpoints))
	for range s.endpoints {
		if out := <-ch; out.ok {
			results = append(results, out.location)
		}
	}
	return results
}

// consensus 对多个定位结果做一致性判断：
// 城市票数过半才采信城市，否则丢掉城市只保留省份，避免给出确定的错误答案。
func consensus(results []Location) Location {
	if len(results) == 1 {
		return results[0]
	}
	cityVotes := make(map[string]int, len(results))
	for _, item := range results {
		if item.City != "" {
			cityVotes[item.City]++
		}
	}
	best, bestCount := "", 0
	for city, count := range cityVotes {
		if count > bestCount {
			best, bestCount = city, count
		}
	}
	base := results[0]
	if bestCount >= 2 && bestCount*2 >= len(results) {
		base.City = best
		return base
	}
	// 城市不一致：只保留省份，避免断言错误城市
	base.City = ""
	return base
}

// cached 读取未过期的缓存；第三项表示是否命中缓存。
func (s *Service) cached(key string) (Location, bool, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	entry, ok := s.cache[key]
	if !ok || time.Now().After(entry.expires) {
		return Location{}, false, false
	}
	if entry.failure {
		return s.fallback, false, true
	}
	return entry.location, true, true
}

// store 写入缓存，顺便清掉过期条目，避免长期运行后无界增长。
func (s *Service) store(key string, location Location, failure bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	if len(s.cache) > 4096 {
		for k, entry := range s.cache {
			if now.After(entry.expires) {
				delete(s.cache, k)
			}
		}
	}
	ttl := s.ttl
	if failure {
		ttl = s.failureTTL
	}
	s.cache[key] = cacheEntry{location: location, expires: now.Add(ttl), failure: failure}
}

// query 调用单个定位服务端点。
func (s *Service) query(ctx context.Context, endpoint, ip string) (Location, bool) {
	lookupCtx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()
	endpoint = strings.ReplaceAll(endpoint, "{ip}", url.PathEscape(ip))
	req, err := http.NewRequestWithContext(lookupCtx, http.MethodGet, endpoint, nil)
	if err != nil {
		return Location{}, false
	}
	req.Header.Set("User-Agent", "DeepTalk/1.0 (+https://github.com/xjqxz2/deeptalk)")
	req.Header.Set("Accept", "application/json")
	resp, err := s.client.Do(req)
	if err != nil {
		return Location{}, false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return Location{}, false
	}
	var payload struct {
		City        string `json:"city"`
		Region      string `json:"region"`
		CountryName string `json:"country_name"`
		Timezone    string `json:"timezone"`
		Error       bool   `json:"error"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 64*1024)).Decode(&payload); err != nil {
		return Location{}, false
	}
	if payload.Error {
		return Location{}, false
	}
	location := Location{
		City:     strings.TrimSpace(payload.City),
		Region:   strings.TrimSpace(payload.Region),
		Country:  strings.TrimSpace(payload.CountryName),
		Timezone: strings.TrimSpace(payload.Timezone),
	}
	if location.Display() == "" {
		return Location{}, false
	}
	return location, true
}
