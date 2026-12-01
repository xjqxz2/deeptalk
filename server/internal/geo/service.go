package geo

import (
	"context"
	_ "embed"
	"net"
	"strings"
	"sync"

	"github.com/lionsoul2014/ip2region/binding/golang/xdb"
)

// 内嵌 ip2region 的 IPv4 数据文件（约 11MB）。
// 选它的原因：国内城市级精度比境外免费库好（实测同一移动 IP，ipinfo 判杭州、ipapi 限流、
// ip2region 判温州且给出运营商），而且完全离线——没有网络往返、没有限流、没有超时。
//
//go:embed ip2region_v4.xdb
var ip2regionData []byte

// ChinaTimezone 是中国大陆使用的时区；ip2region 不返回时区，只能按国家推断。
const ChinaTimezone = "Asia/Shanghai"

// Options 是定位服务的构造参数。
type Options struct {
	Fallback Location // 私网或查询失败时的兜底位置
}

// Service 把 IP 解析成地理位置，数据来自内嵌的离线库。
type Service struct {
	once     sync.Once
	searcher *xdb.Searcher
	fallback Location
}

// NewService 创建定位服务。数据在第一次查询时加载，避免启动阶段无谓占用内存。
func NewService(opts Options) *Service {
	return &Service{fallback: opts.Fallback}
}

// Fallback 返回兜底位置。
func (s *Service) Fallback() Location { return s.fallback }

// IsPublicIP 判断 IP 是否值得查询；本机、私网、链路本地一律不查。
func IsPublicIP(raw string) net.IP {
	ip := net.ParseIP(strings.TrimSpace(raw))
	if ip == nil || ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsUnspecified() {
		return nil
	}
	return ip
}

// Lookup 解析 IP 对应的位置；私网或查询失败时返回兜底，第二项表示是否命中。
func (s *Service) Lookup(ctx context.Context, rawIP string) (Location, bool) {
	ip := IsPublicIP(rawIP)
	if ip == nil {
		return s.fallback, false
	}
	s.once.Do(func() {
		// 用内存模式：把 xdb 整体载入，单次查询在微秒级
		searcher, err := xdb.NewWithBuffer(xdb.IPv4, ip2regionData)
		if err != nil {
			return
		}
		s.searcher = searcher
	})
	if s.searcher == nil {
		return s.fallback, false
	}
	region, err := s.searcher.Search(ip.String())
	if err != nil || strings.TrimSpace(region) == "" {
		return s.fallback, false
	}
	location := parseRegion(region)
	if location.Display() == "" {
		return s.fallback, false
	}
	return location, true
}

// parseRegion 解析 ip2region 的 region 字符串：国家|省份|城市|ISP|ISO代码。
// 海外数据只有国家与部分省份/城市，缺失字段为空串。
func parseRegion(region string) Location {
	parts := strings.Split(region, "|")
	get := func(index int) string {
		if index < len(parts) {
			return strings.TrimSpace(parts[index])
		}
		return ""
	}
	country := get(0)
	location := Location{
		Country: country,
		Region:  get(1),
		City:    get(2),
		ISP:     get(3),
	}
	// 0 表示该字段无数据（ip2region 用 0 占位）
	for _, field := range []*string{&location.Region, &location.City, &location.ISP} {
		if *field == "0" {
			*field = ""
		}
	}
	if isChina(country) {
		location.Country = "中国"
		location.Timezone = ChinaTimezone
	}
	return location
}

// isChina 判断国家字段是否为中国。
func isChina(country string) bool {
	switch strings.ToLower(strings.TrimSpace(country)) {
	case "中国", "china", "cn":
		return true
	}
	return false
}
