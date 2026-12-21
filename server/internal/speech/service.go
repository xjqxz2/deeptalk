// Package speech 封装语音输入所需的语音识别（DeepSeek ASR）能力。
//
// 为什么由服务端代调 DeepSeek：API Key 不能发到前端；客户端只负责录音并转成
// 16 kHz 单声道 16 位 WAV 上传，密钥由后台配置、AES-GCM 加密存库，每次请求现读现用。
//
// 上游接口（2026-11 开放）：POST https://api.deepseek.com/v1/tools/asr
//   - multipart/form-data 的 file 字段发送 16 位 PCM WAV 或 Ogg Opus；
//   - 单次最长 120 秒、最大 8 MiB、最多 50 个并发；没有语种参数，自动识别；
//   - 成功返回 {"request_id","text","duration_ms"}；400/408/413/429/503/504 为错误。
//
// 本模块只做三件事：校验音频（格式 / 时长 / 大小）、调用上游、把上游错误收敛成
// 可映射的哨兵错误；不碰 HTTP 层，也不依赖 apis 包。
package speech

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"strings"
	"time"

	"gorm.io/gorm"
)

// 与 DeepSeek ASR 文档一致的输入限制。
const (
	// MaxAudioBytes 是单次语音输入允许的音频字节上限（8 MiB，与上游一致）。
	MaxAudioBytes = 8 << 20
	// MaxDurationSec 是单次语音输入允许的最长音频秒数（120 秒，与上游一致）。
	MaxDurationSec = 120
	// MaxDurationMS 是 MaxDurationSec 的毫秒表示。
	MaxDurationMS = MaxDurationSec * 1000
	// DefaultBaseURL 是 DeepSeek 官方 API 地址。
	DefaultBaseURL = "https://api.deepseek.com"
	// DefaultTimeout 是单次识别（上传 + 等待结果）的超时时间。
	// 上游文档的最大音频 120 秒；识别本身通常几秒，留足网络与排队余量。
	DefaultTimeout = 90 * time.Second
	// asrPath 是 DeepSeek 语音识别接口路径。
	asrPath = "/v1/tools/asr"
	// maxResponseBytes 是上游响应体读取上限，正常响应只有一小段 JSON。
	maxResponseBytes = 1 << 20
)

// 统计粒度：后台「语音统计」的四种时间维度。
const (
	GranularityHour  = "hour"  // 每时：最近 24 小时，按小时
	GranularityDay   = "day"   // 每天：最近 30 天，按自然日
	GranularityMonth = "month" // 每月：最近 12 个月，按自然月
	GranularityYear  = "year"  // 每年：最近 5 年，按自然年
)

// 哨兵错误：控制器按 errors.Is 映射成统一信封的错误码与中文提示。
var (
	// ErrNotConfigured 表示后台尚未配置 DeepSeek 语音 Key。
	ErrNotConfigured = errors.New("speech: deepseek api key is not configured")
	// ErrUnsupportedFormat 表示音频既不是 16 位 PCM WAV 也不是 Ogg Opus，或 WAV 参数不受支持。
	ErrUnsupportedFormat = errors.New("speech: unsupported audio format")
	// ErrTooLarge 表示音频超过 8 MiB。
	ErrTooLarge = errors.New("speech: audio exceeds size limit")
	// ErrTooLong 表示录音超过 120 秒。
	ErrTooLong = errors.New("speech: audio exceeds duration limit")
	// ErrEmptyAudio 表示音频为空或时长为 0。
	ErrEmptyAudio = errors.New("speech: empty audio")
	// ErrRejected 表示上游拒绝音频（400，格式不可识别或内容审核未通过）。
	ErrRejected = errors.New("speech: audio rejected by upstream")
	// ErrEmptyTranscript 表示上游成功返回但转写结果为空。
	ErrEmptyTranscript = errors.New("speech: empty transcript")
	// ErrTimeout 表示上游识别超时（本地超时或上游 408/504）。
	ErrTimeout = errors.New("speech: recognition timeout")
	// ErrBusy 表示上游限流或繁忙（429/503），稍后可重试。
	ErrBusy = errors.New("speech: upstream busy")
	// ErrUpstream 表示其它上游调用失败（网络错误、5xx、响应不可解析等）。
	ErrUpstream = errors.New("speech: upstream failure")
	// ErrInvalidGranularity 表示统计粒度不是 hour / day / month / year。
	ErrInvalidGranularity = errors.New("speech: invalid stats granularity")
	// ErrUsageUnavailable 表示语音用量存储未初始化（DB 为 nil，仅测试或未装配时出现）。
	ErrUsageUnavailable = errors.New("speech: usage store is unavailable")
)

// Result 是一次语音识别的结果。
type Result struct {
	Text       string // 转写文本（已去除首尾空白）
	DurationMS int    // 音频时长（毫秒）；优先用上游返回值，缺失时用本地 WAV 头计算值
}

// Config 是语音识别服务的装配参数。
// 由 bootstrap 在组合根注入；测试里可把 BaseURL 指向本地假上游。
type Config struct {
	// APIKey 每次调用时现读后台配置的 DeepSeek 语音 Key（解密后的明文）。
	// 返回空串表示未配置。用函数而不是字符串，是为了后台改完 Key 立即生效、无需重启。
	APIKey func(ctx context.Context) string
	// BaseURL 是上游地址，留空用 DefaultBaseURL。
	BaseURL string
	// Timeout 是单次识别超时，<=0 时用 DefaultTimeout。
	Timeout time.Duration
	// Client 是上游 HTTP 客户端，留空用默认客户端（超时由 context 控制）。
	Client *http.Client
	// Logger 记录识别成功时长与上游错误（只记元信息，不记转写文本）。
	Logger *slog.Logger
	// DB 用于记录每次成功语音转写的时长并支撑后台统计；nil 时 RecordUsage 不落库，
	// Stats 返回 ErrUsageUnavailable（纯转写单测可省略）。
	DB *gorm.DB
	// Location 是统计分桶使用的时区；nil 时用 time.Local（生产容器 TZ=Asia/Shanghai）。
	// 统计按本地自然时间划分小时/天/月/年，不能用 UTC，否则凌晨 0–8 点会落错天。
	Location *time.Location
	// Now 便于测试注入当前时间；nil 时用 time.Now。
	Now func() time.Time
}

// Service 提供语音识别能力。
type Service struct {
	cfg Config
}

// NewService 创建语音识别服务。
// 不校验 Key 是否存在：未配置时服务仍可用，由 Enabled() 告诉前端隐藏入口。
func NewService(cfg Config) *Service {
	if cfg.BaseURL == "" {
		cfg.BaseURL = DefaultBaseURL
	}
	if cfg.Timeout <= 0 {
		cfg.Timeout = DefaultTimeout
	}
	if cfg.Client == nil {
		cfg.Client = &http.Client{}
	}
	return &Service{cfg: cfg}
}

// apiKey 返回当前生效的 DeepSeek 语音 Key；未配置或 service 为 nil 时返回空串。
func (s *Service) apiKey(ctx context.Context) string {
	if s == nil || s.cfg.APIKey == nil {
		return ""
	}
	return strings.TrimSpace(s.cfg.APIKey(ctx))
}

// Enabled 返回当前是否已配置语音 Key（后台保存后立即反映）。
func (s *Service) Enabled(ctx context.Context) bool {
	return s != nil && s.apiKey(ctx) != ""
}

// now 返回当前时间（测试可注入固定时间）。
func (s *Service) now() time.Time {
	if s != nil && s.cfg.Now != nil {
		return s.cfg.Now()
	}
	return time.Now()
}

// location 返回统计分桶时区；未配置时用进程本地时区。
func (s *Service) location() *time.Location {
	if s != nil && s.cfg.Location != nil {
		return s.cfg.Location
	}
	return time.Local
}

// RecordUsage 记录一次成功语音转写的音频时长。
//
// 只写本地用量表，不影响用户拿到转写结果：写入失败由调用方记日志即可。
// BillableSeconds 与 DeepSeek ASR 计费口径一致：向上取整到秒，不足 1 秒按 1 秒。
func (s *Service) RecordUsage(ctx context.Context, userID uint, durationMS int) error {
	if s == nil || s.cfg.DB == nil || durationMS <= 0 {
		return nil
	}
	billable := (durationMS + 999) / 1000
	if billable < 1 {
		billable = 1
	}
	return dalCreateUsage(ctx, s.cfg.DB, &Usage{
		UserID:          userID,
		DurationMS:      durationMS,
		BillableSeconds: billable,
		CreatedAt:       s.now(),
	})
}

// UsageBucket 是某个时间桶内的语音用量汇总。
type UsageBucket struct {
	Key             string // 桶键：小时 YYYY-MM-DD HH:00 / 天 YYYY-MM-DD / 月 YYYY-MM / 年 YYYY
	Label           string // 图表横轴短标签：HH:00 / MM-DD / YYYY-MM / YYYY
	Count           int64  // 成功转写次数
	DurationMS      int64  // 音频总时长（毫秒）
	BillableSeconds int64  // 计费总秒数（逐条向上取整到秒后求和）
}

// UsageTotals 是统计窗口内的语音用量合计。
type UsageTotals struct {
	Count           int64 // 成功转写次数
	DurationMS      int64 // 音频总时长（毫秒）
	BillableSeconds int64 // 计费总秒数
}

// UsageStats 是后台语音统计结果。
type UsageStats struct {
	Granularity string        // 统计粒度
	Buckets     []UsageBucket // 按时间升序、没有数据的桶补零
	Totals      UsageTotals   // 窗口内合计
}

// statsWindow 是统计窗口的桶定义（升序），由粒度与当前时间决定。
type statsWindow struct {
	keys   []string  // 每个桶的键，用于匹配记录
	labels []string  // 每个桶的短标签
	start  time.Time // 窗口起点（含，本地时区）
}

// buildStatsWindow 按粒度生成窗口：每时 24 桶（最近 24 小时）、每天 30 桶（最近 30 天）、
// 每月 12 桶（最近 12 个月）、每年 5 桶（最近 5 年）；都包含当前所在区间，且无数据的桶补零。
func buildStatsWindow(granularity string, now time.Time, loc *time.Location) (statsWindow, error) {
	now = now.In(loc)
	switch granularity {
	case GranularityHour:
		// 最近 24 小时：从当前整点往前推 23 小时，含当前小时。
		base := time.Date(now.Year(), now.Month(), now.Day(), now.Hour(), 0, 0, 0, loc)
		start := base.Add(-23 * time.Hour)
		w := statsWindow{start: start, keys: make([]string, 0, 24), labels: make([]string, 0, 24)}
		for i := 0; i < 24; i++ {
			t := start.Add(time.Duration(i) * time.Hour)
			w.keys = append(w.keys, t.Format("2006-01-02 15:00"))
			w.labels = append(w.labels, t.Format("15:04"))
		}
		return w, nil
	case GranularityDay:
		// 最近 30 天：含今天，从 29 天前的 0 点开始。
		today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, loc)
		start := today.AddDate(0, 0, -29)
		w := statsWindow{start: start, keys: make([]string, 0, 30), labels: make([]string, 0, 30)}
		for i := 0; i < 30; i++ {
			t := start.AddDate(0, 0, i)
			w.keys = append(w.keys, t.Format("2006-01-02"))
			w.labels = append(w.labels, t.Format("01-02"))
		}
		return w, nil
	case GranularityMonth:
		// 最近 12 个月：含本月，从 11 个月前的 1 号开始。
		start := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, loc).AddDate(0, -11, 0)
		w := statsWindow{start: start, keys: make([]string, 0, 12), labels: make([]string, 0, 12)}
		for i := 0; i < 12; i++ {
			t := start.AddDate(0, i, 0)
			key := t.Format("2006-01")
			w.keys = append(w.keys, key)
			w.labels = append(w.labels, key)
		}
		return w, nil
	case GranularityYear:
		// 最近 5 年：含今年，从 4 年前的 1 月 1 日开始。
		start := time.Date(now.Year()-4, time.January, 1, 0, 0, 0, 0, loc)
		w := statsWindow{start: start, keys: make([]string, 0, 5), labels: make([]string, 0, 5)}
		for i := 0; i < 5; i++ {
			t := start.AddDate(i, 0, 0)
			key := t.Format("2006")
			w.keys = append(w.keys, key)
			w.labels = append(w.labels, key)
		}
		return w, nil
	default:
		return statsWindow{}, ErrInvalidGranularity
	}
}

// bucketKeyFor 把一条记录的时间按粒度映射到桶键；与 buildStatsWindow 的键格式必须一致。
func bucketKeyFor(granularity string, t time.Time) string {
	switch granularity {
	case GranularityHour:
		return t.Format("2006-01-02 15:00")
	case GranularityDay:
		return t.Format("2006-01-02")
	case GranularityMonth:
		return t.Format("2006-01")
	case GranularityYear:
		return t.Format("2006")
	default:
		return ""
	}
}

// Stats 按粒度统计语音用量，返回补零后的时间序列与窗口合计。
//
// 时区：按 Location（默认进程本地时区，容器 TZ=Asia/Shanghai）划分自然小时/天/月/年，
// 不能用 UTC，否则北京时间 0–8 点的记录会落到前一天/前一月。
func (s *Service) Stats(ctx context.Context, granularity string) (UsageStats, error) {
	if s == nil || s.cfg.DB == nil {
		return UsageStats{}, ErrUsageUnavailable
	}
	loc := s.location()
	window, err := buildStatsWindow(granularity, s.now(), loc)
	if err != nil {
		return UsageStats{}, err
	}
	// 多取 48 小时冗余：SQLite 按文本比较带时区偏移的时间，边界可能漏行；
	// 真正的窗口归属交给 Go 按本地时区分桶（窗口外/未来时间不会命中桶键，自动忽略）。
	rows, err := dalListUsageSince(ctx, s.cfg.DB, window.start.Add(-48*time.Hour))
	if err != nil {
		return UsageStats{}, fmt.Errorf("speech: list usage: %w", err)
	}
	index := make(map[string]int, len(window.keys))
	for i, key := range window.keys {
		index[key] = i
	}
	buckets := make([]UsageBucket, len(window.keys))
	for i := range window.keys {
		buckets[i] = UsageBucket{Key: window.keys[i], Label: window.labels[i]}
	}
	for _, row := range rows {
		idx, ok := index[bucketKeyFor(granularity, row.CreatedAt.In(loc))]
		if !ok {
			continue
		}
		buckets[idx].Count++
		buckets[idx].DurationMS += int64(row.DurationMS)
		buckets[idx].BillableSeconds += int64(row.BillableSeconds)
	}
	var totals UsageTotals
	for i := range buckets {
		totals.Count += buckets[i].Count
		totals.DurationMS += buckets[i].DurationMS
		totals.BillableSeconds += buckets[i].BillableSeconds
	}
	return UsageStats{Granularity: granularity, Buckets: buckets, Totals: totals}, nil
}

// audioInfo 是从音频内容中识别出的格式信息，用于选择上传给上游的 MIME 与文件名。
type audioInfo struct {
	format      string // wav / ogg-opus
	contentType string // 上传给上游的 Content-Type
	fileName    string // 上传给上游的文件名（上游按内容判断，文件名仅便于排查）
	durationMS  int    // 本地可确定的时长（WAV 头计算；Ogg Opus 为 0，交由上游校验）
}

// allowedSampleRates 是 DeepSeek ASR 文档列出的 WAV 采样率白名单。
var allowedSampleRates = map[uint32]bool{
	8000: true, 16000: true, 22050: true, 24000: true,
	32000: true, 44100: true, 48000: true,
}

// Transcribe 校验音频并调用 DeepSeek ASR 转写为文字。
//
// 调用方负责在进入前限制请求体大小；本函数仍会再次校验，避免绕过控制器直接调用时
// 把过大或非法音频发到上游。空文本视为失败（ErrEmptyTranscript），由前端提示重录。
func (s *Service) Transcribe(ctx context.Context, audio []byte) (Result, error) {
	if s == nil {
		return Result{}, ErrNotConfigured
	}
	key := s.apiKey(ctx)
	if key == "" {
		return Result{}, ErrNotConfigured
	}
	info, err := inspectAudio(audio)
	if err != nil {
		return Result{}, err
	}

	// 手工拼 multipart/form-data：会场固定只有 file 一个字段，
	// 且上游按文件内容判断格式，不需要额外表单字段。
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	header := make(textproto.MIMEHeader)
	header.Set("Content-Disposition", fmt.Sprintf(`form-data; name="file"; filename="%s"`, info.fileName))
	header.Set("Content-Type", info.contentType)
	part, err := writer.CreatePart(header)
	if err != nil {
		return Result{}, fmt.Errorf("%w: build multipart: %v", ErrUpstream, err)
	}
	if _, err := part.Write(audio); err != nil {
		return Result{}, fmt.Errorf("%w: write multipart: %v", ErrUpstream, err)
	}
	if err := writer.Close(); err != nil {
		return Result{}, fmt.Errorf("%w: close multipart: %v", ErrUpstream, err)
	}

	reqCtx, cancel := context.WithTimeout(ctx, s.cfg.Timeout)
	defer cancel()
	endpoint := strings.TrimRight(s.cfg.BaseURL, "/") + asrPath
	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, endpoint, &body)
	if err != nil {
		return Result{}, fmt.Errorf("%w: new request: %v", ErrUpstream, err)
	}
	req.Header.Set("Authorization", "Bearer "+key)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	req.Header.Set("Accept", "application/json")

	resp, err := s.cfg.Client.Do(req)
	if err != nil {
		// 本地超时（context.DeadlineExceeded）与上游超时归为同一类，前端提示重试即可。
		if errors.Is(err, context.DeadlineExceeded) || errors.Is(reqCtx.Err(), context.DeadlineExceeded) {
			return Result{}, ErrTimeout
		}
		return Result{}, fmt.Errorf("%w: %v", ErrUpstream, err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))

	switch resp.StatusCode {
	case http.StatusOK:
		// 正常分支继续解析
	case http.StatusBadRequest:
		// 400 表示音频不可识别，或触发了上游内容审核。
		return Result{}, fmt.Errorf("%w: %s", ErrRejected, upstreamMessage(raw))
	case http.StatusRequestTimeout, http.StatusGatewayTimeout:
		return Result{}, ErrTimeout
	case http.StatusRequestEntityTooLarge:
		return Result{}, ErrTooLarge
	case http.StatusTooManyRequests, http.StatusServiceUnavailable:
		return Result{}, fmt.Errorf("%w: HTTP %d", ErrBusy, resp.StatusCode)
	default:
		return Result{}, fmt.Errorf("%w: HTTP %d %s", ErrUpstream, resp.StatusCode, upstreamMessage(raw))
	}

	var parsed struct {
		RequestID  string `json:"request_id"`  // 上游请求 ID，仅用于日志排查
		Text       string `json:"text"`        // 转写文本
		DurationMS int    `json:"duration_ms"` // 音频时长（毫秒）
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return Result{}, fmt.Errorf("%w: invalid response json", ErrUpstream)
	}
	text := strings.TrimSpace(parsed.Text)
	if text == "" {
		return Result{}, ErrEmptyTranscript
	}
	durationMS := parsed.DurationMS
	if durationMS <= 0 {
		durationMS = info.durationMS
	}
	if s.cfg.Logger != nil {
		s.cfg.Logger.Info("speech transcribe ok",
			"request_id", parsed.RequestID,
			"duration_ms", durationMS,
			"text_len", len([]rune(text)),
		)
	}
	return Result{Text: text, DurationMS: durationMS}, nil
}

// upstreamMessage 提取上游错误体里的 message，仅用于日志与内部错误链，不直接展示给用户。
func upstreamMessage(raw []byte) string {
	var parsed struct {
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(raw, &parsed); err == nil && parsed.Error.Message != "" {
		return parsed.Error.Message
	}
	text := strings.TrimSpace(string(raw))
	if len([]rune(text)) > 200 {
		text = string([]rune(text)[:200])
	}
	return text
}

// inspectAudio 校验音频字节并识别格式。
// 先按 RIFF/WAVE 头分支解析 WAV，再检查 Ogg Opus 魔数；其余一律拒绝。
func inspectAudio(audio []byte) (audioInfo, error) {
	if len(audio) == 0 {
		return audioInfo{}, ErrEmptyAudio
	}
	if len(audio) > MaxAudioBytes {
		return audioInfo{}, ErrTooLarge
	}
	if len(audio) >= 12 && string(audio[0:4]) == "RIFF" && string(audio[8:12]) == "WAVE" {
		return parseWAV(audio)
	}
	if isOggOpus(audio) {
		// Ogg Opus 的时长与采样参数由上游校验（DeepSeek 限制 ≤120 秒、≤8 MiB）；
		// 本地只确认容器与编码标记，避免把明显无关的文件发出去。
		return audioInfo{
			format:      "ogg-opus",
			contentType: "audio/ogg",
			fileName:    "speech.ogg",
		}, nil
	}
	return audioInfo{}, ErrUnsupportedFormat
}

// parseWAV 解析并校验 16 位 PCM WAV。
//
// 校验项与 DeepSeek 文档对齐：PCM、16 位、单/双声道、采样率在允许列表内、
// 音频数据非空且不超过 120 秒。头部声明与实际长度不符（被截断或伪造）也拒绝。
func parseWAV(data []byte) (audioInfo, error) {
	info := audioInfo{format: "wav", contentType: "audio/wav", fileName: "speech.wav"}
	var (
		hasFmt        bool
		audioFormat   uint16
		channels      uint16
		sampleRate    uint32
		bitsPerSample uint16
		hasData       bool
		dataSize      uint32
	)
	// 从 WAV 头之后开始遍历 RIFF 块（fmt、data，允许中间有 LIST 等其它块）。
	offset := 12
	for offset+8 <= len(data) {
		chunkID := string(data[offset : offset+4])
		chunkSize := int(binary.LittleEndian.Uint32(data[offset+4 : offset+8]))
		payload := offset + 8
		if chunkSize < 0 || payload+chunkSize > len(data) {
			// 块声明长度超过实际字节：文件被截断或不是合法 WAV。
			return info, ErrUnsupportedFormat
		}
		switch chunkID {
		case "fmt ":
			if chunkSize < 16 {
				return info, ErrUnsupportedFormat
			}
			audioFormat = binary.LittleEndian.Uint16(data[payload : payload+2])
			channels = binary.LittleEndian.Uint16(data[payload+2 : payload+4])
			sampleRate = binary.LittleEndian.Uint32(data[payload+4 : payload+8])
			bitsPerSample = binary.LittleEndian.Uint16(data[payload+14 : payload+16])
			hasFmt = true
		case "data":
			dataSize = uint32(chunkSize)
			hasData = true
		}
		if hasData {
			// data 块之后是音频负载，不再按块解析。
			break
		}
		next := payload + chunkSize
		if chunkSize%2 == 1 {
			next++ // RIFF 块按偶数字节对齐
		}
		offset = next
	}
	if !hasFmt || !hasData {
		return info, ErrUnsupportedFormat
	}
	if audioFormat != 1 || bitsPerSample != 16 {
		// 只接受未压缩 PCM、16 位；浮点或 8 位 WAV 上游不支持。
		return info, ErrUnsupportedFormat
	}
	if channels != 1 && channels != 2 {
		return info, ErrUnsupportedFormat
	}
	if !allowedSampleRates[sampleRate] {
		return info, ErrUnsupportedFormat
	}
	if dataSize == 0 {
		return info, ErrEmptyAudio
	}
	bytesPerSecond := uint64(sampleRate) * uint64(channels) * 2
	if uint64(dataSize) > bytesPerSecond*MaxDurationSec {
		return info, ErrTooLong
	}
	info.durationMS = int(uint64(dataSize) * 1000 / bytesPerSecond)
	return info, nil
}

// isOggOpus 判断是否为 Ogg 容器且含 OpusHead 标识（Ogg Opus 的前几页必有该标识）。
func isOggOpus(data []byte) bool {
	if len(data) < 36 || !bytes.HasPrefix(data, []byte("OggS")) {
		return false
	}
	limit := len(data)
	if limit > 512 {
		limit = 512
	}
	return bytes.Contains(data[:limit], []byte("OpusHead"))
}
