package proxy

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"ghproxy/config"

	"github.com/WJQSERVER-STUDIO/go-utils/limitreader"
	"github.com/infinite-iroha/touka"
	"golang.org/x/time/rate"
)

// restoreBandwidthGlobals 保存并恢复包级带宽限制变量，
// 并把 limitreader 的全局限速器复位为不限速（它同样是包级全局状态）。
func restoreBandwidthGlobals(t *testing.T) {
	t.Helper()
	oldLimit, oldBurst := bandwidthLimit, bandwidthBurst
	t.Cleanup(func() {
		bandwidthLimit, bandwidthBurst = oldLimit, oldBurst
		limitreader.SetGlobalRateLimit(rate.Inf, 0)
	})
}

// bandwidthCfg 构造一份启用了带宽限制的配置，调用方按需覆盖字段。
func bandwidthCfg(totalLimit, totalBurst, singleLimit, singleBurst string) *config.Config {
	return &config.Config{RateLimit: config.RateLimitConfig{
		BandwidthLimit: config.BandwidthLimitConfig{
			Enabled:     true,
			TotalLimit:  totalLimit,
			TotalBurst:  totalBurst,
			SingleLimit: singleLimit,
			SingleBurst: singleBurst,
		},
	}}
}

func TestSetGlobalRateLimit_Disabled(t *testing.T) {
	restoreBandwidthGlobals(t)
	cfg := &config.Config{}
	if err := SetGlobalRateLimit(cfg); err != nil {
		t.Fatalf("SetGlobalRateLimit: %v", err)
	}
}

func TestSetGlobalRateLimit_EnabledValid(t *testing.T) {
	restoreBandwidthGlobals(t)
	cfg := bandwidthCfg("10mbps", "2mbps", "1mbps", "2mbps")

	if err := SetGlobalRateLimit(cfg); err != nil {
		t.Fatalf("SetGlobalRateLimit: %v", err)
	}
	if bandwidthLimit <= 0 {
		t.Fatalf("bandwidthLimit = %v, 期望 > 0", bandwidthLimit)
	}
	if bandwidthBurst <= 0 {
		t.Fatalf("bandwidthBurst = %v, 期望 > 0", bandwidthBurst)
	}
	if int64(bandwidthBurst) < minBurstBytes {
		t.Fatalf("bandwidthBurst = %d, 期望 >= %d", int64(bandwidthBurst), minBurstBytes)
	}
}

// TestSetGlobalRateLimit_LimitUnlimitedAllowed 验证限速字段允许写 "-1"（不限速）。
//
// bandwidthLimit/bandwidthBurst 是单连接限速，包级变量只反映 single* 两个字段；
// global 限速由 limitreader 内部维护，不在这里断言。
func TestSetGlobalRateLimit_LimitUnlimitedAllowed(t *testing.T) {
	t.Run("totalLimit 写 -1 被接受", func(t *testing.T) {
		restoreBandwidthGlobals(t)
		cfg := bandwidthCfg("-1", "2mbps", "1mbps", "2mbps")
		if err := SetGlobalRateLimit(cfg); err != nil {
			t.Fatalf("totalLimit 写 -1 应当被接受: %v", err)
		}
	})

	t.Run("singleLimit 写 -1 被接受且落到包级变量", func(t *testing.T) {
		restoreBandwidthGlobals(t)
		cfg := bandwidthCfg("10mbps", "2mbps", "-1", "2mbps")
		if err := SetGlobalRateLimit(cfg); err != nil {
			t.Fatalf("singleLimit 写 -1 应当被接受: %v", err)
		}
		if bandwidthLimit != rate.Inf {
			t.Fatalf("bandwidthLimit = %v, 期望 rate.Inf", bandwidthLimit)
		}
	})

	// 限速为不限速时 burst 不生效（库会忽略它），因此不做 32KB 下限校验。
	t.Run("limit 为 -1 时不对 burst 做下限校验", func(t *testing.T) {
		restoreBandwidthGlobals(t)
		cfg := bandwidthCfg("-1", "1kb", "-1", "1kb")
		if err := SetGlobalRateLimit(cfg); err != nil {
			t.Fatalf("limit 为 -1 时小 burst 应当被接受: %v", err)
		}
	})
}

// TestSetGlobalRateLimit_UndefinedRateIsRejected 验证字面量 "0" 被拒绝，
// 且错误信息能定位到具体配置项。
func TestSetGlobalRateLimit_UndefinedRateIsRejected(t *testing.T) {
	cases := []struct {
		name      string
		cfg       *config.Config
		wantField string
	}{
		{
			name:      "totalLimit",
			cfg:       bandwidthCfg("0", "2mbps", "1mbps", "2mbps"),
			wantField: fieldTotalLimit,
		},
		{
			name:      "totalBurst",
			cfg:       bandwidthCfg("10mbps", "0", "1mbps", "2mbps"),
			wantField: fieldTotalBurst,
		},
		{
			name:      "singleLimit",
			cfg:       bandwidthCfg("10mbps", "2mbps", "0", "2mbps"),
			wantField: fieldSingleLimit,
		},
		{
			name:      "singleBurst",
			cfg:       bandwidthCfg("10mbps", "2mbps", "1mbps", "0"),
			wantField: fieldSingleBurst,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			restoreBandwidthGlobals(t)
			err := SetGlobalRateLimit(tc.cfg)
			if err == nil {
				t.Fatal("期望返回错误, 实际为 nil")
			}
			if !strings.Contains(err.Error(), tc.wantField) {
				t.Fatalf("错误信息缺少字段名 %q: %v", tc.wantField, err)
			}
			if !strings.Contains(err.Error(), "-1") && !strings.Contains(err.Error(), "32kb") {
				t.Fatalf("错误信息没有给出可用的取值提示: %v", err)
			}
		})
	}
}

// TestSetGlobalRateLimit_BurstUnlimitedRejected 验证 burst 字段不接受 "-1"。
//
// rate.Inf 无法安全转成 int（会变成 int64 最小值），
// 令牌桶容量必须是一个具体字节数。
func TestSetGlobalRateLimit_BurstUnlimitedRejected(t *testing.T) {
	cases := []struct {
		name      string
		cfg       *config.Config
		wantField string
	}{
		{
			name:      "totalBurst",
			cfg:       bandwidthCfg("10mbps", "-1", "1mbps", "2mbps"),
			wantField: fieldTotalBurst,
		},
		{
			name:      "singleBurst",
			cfg:       bandwidthCfg("10mbps", "2mbps", "1mbps", "-1"),
			wantField: fieldSingleBurst,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			restoreBandwidthGlobals(t)
			err := SetGlobalRateLimit(tc.cfg)
			if err == nil {
				t.Fatal("burst 字段写 -1 应当被拒绝")
			}
			if !strings.Contains(err.Error(), tc.wantField) {
				t.Fatalf("错误信息缺少字段名 %q: %v", tc.wantField, err)
			}
		})
	}
}

// TestSetGlobalRateLimit_BurstTooSmall 验证 burst 小于 32KB 时启动即失败。
//
// 限速读取用 32KB 缓冲申请令牌，burst 更小会让响应体完全无法传输，
// 必须在启动期就拒绝，而不是等到运行期每个请求都失败。
func TestSetGlobalRateLimit_BurstTooSmall(t *testing.T) {
	cases := []struct {
		name      string
		cfg       *config.Config
		wantField string
	}{
		{
			name:      "totalBurst",
			cfg:       bandwidthCfg("10mbps", "10kb", "1mbps", "2mbps"),
			wantField: fieldTotalBurst,
		},
		{
			name:      "singleBurst",
			cfg:       bandwidthCfg("10mbps", "2mbps", "1mbps", "10kb"),
			wantField: fieldSingleBurst,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			restoreBandwidthGlobals(t)
			err := SetGlobalRateLimit(tc.cfg)
			if err == nil {
				t.Fatal("burst 小于 32KB 应当被拒绝")
			}
			if !strings.Contains(err.Error(), tc.wantField) {
				t.Fatalf("错误信息缺少字段名 %q: %v", tc.wantField, err)
			}
			if !strings.Contains(err.Error(), "32768") {
				t.Fatalf("错误信息没有给出下限字节数: %v", err)
			}
		})
	}
}

// TestSetGlobalRateLimit_BurstExactly32KB 验证 32KB 是合法的下限。
func TestSetGlobalRateLimit_BurstExactly32KB(t *testing.T) {
	restoreBandwidthGlobals(t)
	cfg := bandwidthCfg("10mbps", "32kb", "1mbps", "32kb")

	if err := SetGlobalRateLimit(cfg); err != nil {
		t.Fatalf("burst 恰好 32KB 应当被接受: %v", err)
	}
	if int64(bandwidthBurst) != minBurstBytes {
		t.Fatalf("bandwidthBurst = %d, 期望 %d", int64(bandwidthBurst), minBurstBytes)
	}
}

func TestSetBandwidthLimit_Invalid(t *testing.T) {
	restoreBandwidthGlobals(t)
	cfg := bandwidthCfg("10mbps", "2mbps", "not-a-rate", "2mbps")

	err := SetBandwidthLimit(cfg)
	if err == nil {
		t.Fatal("期望返回错误, 实际为 nil")
	}
	if !strings.Contains(err.Error(), fieldSingleLimit) {
		t.Fatalf("错误信息缺少字段名 %q: %v", fieldSingleLimit, err)
	}
}

// plainCopyWriter 只实现 io.Writer（故意不实现 io.ReaderFrom），
// 以便 io.Copy 走 copyBuffer 的 32KB 缓冲路径——与 touka 的 WriteStream / SetBodyStream
// 经 iox.Copy 复制响应体时的行为一致。
type plainCopyWriter struct {
	n int64
}

func (p *plainCopyWriter) Write(b []byte) (int, error) {
	p.n += int64(len(b))
	return len(b), nil
}

// TestSetGlobalRateLimit_DisabledResetsGlobals 验证关闭限速时把包级单连接限速复位为不限速。
func TestSetGlobalRateLimit_DisabledResetsGlobals(t *testing.T) {
	restoreBandwidthGlobals(t)
	// 先启用一次，留下有限的单连接限速。
	if err := SetGlobalRateLimit(bandwidthCfg("10mbps", "2mbps", "1mbps", "2mbps")); err != nil {
		t.Fatalf("SetGlobalRateLimit: %v", err)
	}
	if bandwidthLimit <= 0 {
		t.Fatalf("bandwidthLimit = %v, 期望 > 0", bandwidthLimit)
	}

	if err := SetGlobalRateLimit(&config.Config{}); err != nil {
		t.Fatalf("禁用: %v", err)
	}
	if bandwidthLimit != rate.Inf || bandwidthBurst != 0 {
		t.Fatalf("禁用后应复位为不限速, 实际 limit=%v burst=%v", bandwidthLimit, bandwidthBurst)
	}
}

// TestSetBandwidthLimit_DisabledResetsGlobals 验证 SetBandwidthLimit 在禁用时也复位单连接限速。
func TestSetBandwidthLimit_DisabledResetsGlobals(t *testing.T) {
	restoreBandwidthGlobals(t)
	if err := SetBandwidthLimit(bandwidthCfg("10mbps", "2mbps", "1mbps", "2mbps")); err != nil {
		t.Fatalf("SetBandwidthLimit: %v", err)
	}
	if err := SetBandwidthLimit(&config.Config{}); err != nil {
		t.Fatalf("禁用: %v", err)
	}
	if bandwidthLimit != rate.Inf || bandwidthBurst != 0 {
		t.Fatalf("禁用后应复位为不限速, 实际 limit=%v burst=%v", bandwidthLimit, bandwidthBurst)
	}
}

// TestSetGlobalRateLimit_BurstOverflowRejected 验证超出 int 范围的 burst 被拒绝，
// 且报错带的是原始量级（不是越界转换后的负值）。
func TestSetGlobalRateLimit_BurstOverflowRejected(t *testing.T) {
	restoreBandwidthGlobals(t)
	cfg := bandwidthCfg("10mbps", "99999999999999999999999", "1mbps", "2mbps")

	err := SetGlobalRateLimit(cfg)
	if err == nil {
		t.Fatal("超大 burst 应当被拒绝")
	}
	if !strings.Contains(err.Error(), fieldTotalBurst) {
		t.Fatalf("错误信息缺少字段名 %q: %v", fieldTotalBurst, err)
	}
	if strings.Contains(err.Error(), "-9223372036854775808") {
		t.Fatalf("错误信息出现越界转换后的负值: %v", err)
	}
}

// TestSetGlobalRateLimit_GlobalLimiterActive 验证全局限速器真的被装上了：
// totalLimit 有限时，读超过 burst 的数据会被拦住（ctx 超时）；
// totalLimit 为 "-1" 时同样的拷贝必须顺利完成。
func TestSetGlobalRateLimit_GlobalLimiterActive(t *testing.T) {
	payload := strings.Repeat("A", 64*1024)

	t.Run("totalLimit 有限时全局限速器生效", func(t *testing.T) {
		restoreBandwidthGlobals(t)
		// 1 字节/秒 + 32KB 桶：第一次读用满桶通过，第二次读要被令牌卡住直到 ctx 超时。
		if err := SetGlobalRateLimit(bandwidthCfg("1", "32kb", "-1", "32kb")); err != nil {
			t.Fatalf("SetGlobalRateLimit: %v", err)
		}

		ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
		defer cancel()

		r := limitreader.NewRateLimitedReader(strings.NewReader(payload), rate.Inf, minBurstBytes, ctx)
		if _, err := io.Copy(&plainCopyWriter{}, r); err == nil {
			t.Fatal("期望全局限速器在 ctx 超时前拦住读取, 实际无错误")
		}
	})

	t.Run("totalLimit 为 -1 时全局限速器不生效", func(t *testing.T) {
		restoreBandwidthGlobals(t)
		if err := SetGlobalRateLimit(bandwidthCfg("-1", "32kb", "-1", "32kb")); err != nil {
			t.Fatalf("SetGlobalRateLimit: %v", err)
		}

		ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
		defer cancel()

		r := limitreader.NewRateLimitedReader(strings.NewReader(payload), rate.Inf, minBurstBytes, ctx)
		n, err := io.Copy(&plainCopyWriter{}, r)
		if err != nil {
			t.Fatalf("不限速时拷贝应当成功: %v", err)
		}
		if n != int64(len(payload)) {
			t.Fatalf("写出字节数 = %d, 期望 %d", n, len(payload))
		}
	})
}

// recordingReader 记录每次 Read 收到的缓冲区长度。
type recordingReader struct {
	sizes []int
}

func (r *recordingReader) Read(p []byte) (int, error) {
	r.sizes = append(r.sizes, len(p))
	return 0, io.EOF
}

// TestWriteStream_BufferSizeMatchesMinBurstBytes 把 32KB 下限钉在本仓真实复制路径上：
// 响应体经 touka Context.WriteStream → iox.Copy 复制，实际申请的读缓冲大小
// 必须恰好等于 minBurstBytes，否则 burst 下限的推导就不成立。
func TestWriteStream_BufferSizeMatchesMinBurstBytes(t *testing.T) {
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/x", nil)
	c, _ := touka.CreateTestContextWithRequest(rec, req)

	rr := &recordingReader{}
	if _, err := c.WriteStream(rr); err != nil {
		t.Fatalf("WriteStream: %v", err)
	}
	if len(rr.sizes) == 0 {
		t.Fatal("WriteStream 没有调用过 Read")
	}
	for _, size := range rr.sizes {
		if size != minBurstBytes {
			t.Fatalf("读缓冲大小 = %d, 期望等于 minBurstBytes = %d（若该值变化需同步调整 burst 下限）", size, minBurstBytes)
		}
	}
}

// TestRateLimitedReader_BurstMustCoverCopyBuffer 固定住限速读取的真实约束：
//
// 响应体复制走 32KB 缓冲 ⇒ 限速读取器每次按 len(p)=32768 向令牌桶申请令牌；
// x/time/rate 的 WaitN 在 n > burst 时直接返回错误。
// 因此 burst 小于 32KB 时响应体一个字节也传不出去（wrote=0），
// 这正是 validateBurst 把下限设为 32KB 的依据。
func TestRateLimitedReader_BurstMustCoverCopyBuffer(t *testing.T) {
	payload := strings.Repeat("A", 64*1024)
	// 限速取得足够大，避免测试因为令牌等待而变慢。
	const limit = 10 << 20

	t.Run("burst 小于读缓冲时完全无法传输", func(t *testing.T) {
		r := limitreader.NewRateLimitedReader(strings.NewReader(payload), limit, minBurstBytes-1, context.Background())
		dst := &plainCopyWriter{}
		n, err := io.Copy(dst, r)
		if err == nil {
			t.Fatal("期望 WaitN 因 burst 不足而报错, 实际无错误")
		}
		if n != 0 {
			t.Fatalf("写出字节数 = %d, 期望 0", n)
		}
		if !strings.Contains(err.Error(), "exceeds limiter's burst") {
			t.Fatalf("错误信息 = %q, 期望包含 exceeds limiter's burst", err.Error())
		}
	})

	t.Run("burst 恰好等于读缓冲时可以正常传输", func(t *testing.T) {
		r := limitreader.NewRateLimitedReader(strings.NewReader(payload), limit, minBurstBytes, context.Background())
		dst := &plainCopyWriter{}
		n, err := io.Copy(dst, r)
		if err != nil {
			t.Fatalf("io.Copy: %v", err)
		}
		if n != int64(len(payload)) {
			t.Fatalf("写出字节数 = %d, 期望 %d", n, len(payload))
		}
	})
}
