package proxy

import (
	"testing"

	"ghproxy/config"

	"github.com/WJQSERVER-STUDIO/go-utils/limitreader"
)

// restoreBandwidthGlobals 保存并恢复包级带宽限制变量。
func restoreBandwidthGlobals(t *testing.T) {
	t.Helper()
	oldLimit, oldBurst := bandwidthLimit, bandwidthBurst
	t.Cleanup(func() {
		bandwidthLimit, bandwidthBurst = oldLimit, oldBurst
	})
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
	cfg := &config.Config{RateLimit: config.RateLimitConfig{
		BandwidthLimit: config.BandwidthLimitConfig{
			Enabled:     true,
			TotalLimit:  "10mbps",
			TotalBurst:  "2mbps",
			SingleLimit: "1mbps",
			SingleBurst: "2mbps",
		},
	}}

	if err := SetGlobalRateLimit(cfg); err != nil {
		t.Fatalf("SetGlobalRateLimit: %v", err)
	}
	if bandwidthLimit <= 0 {
		t.Fatalf("bandwidthLimit = %v, 期望 > 0", bandwidthLimit)
	}
	if bandwidthBurst <= 0 {
		t.Fatalf("bandwidthBurst = %v, 期望 > 0", bandwidthBurst)
	}
}

// TestSetGlobalRateLimit_UndefinedRateReturnsError 记录当前实现对 "0" 速率字符串的处理结果。
//
// UnDefiendRateStringErrHandle 依赖 errors.Is(err, &limitreader.UnDefiendRateStringErr{})，
// 而 UnDefiendRateStringErr 没有实现 Is 方法，errors.Is 对指针类型走的是指针相等比较，
// 因此 "0" 产生的错误不会被吞掉，SetGlobalRateLimit 会把它返回给调用方
// （最终导致 main.go 的 InitReq 以 os.Exit(1) 退出）。
// 若将来决定放行 "0"（改用 errors.As 或给该错误类型实现 Is），本用例需要同步更新。
func TestSetGlobalRateLimit_UndefinedRateReturnsError(t *testing.T) {
	restoreBandwidthGlobals(t)
	cfg := &config.Config{RateLimit: config.RateLimitConfig{
		BandwidthLimit: config.BandwidthLimitConfig{
			Enabled:     true,
			TotalLimit:  "0",
			TotalBurst:  "1mbps",
			SingleLimit: "1mbps",
			SingleBurst: "-1",
		},
	}}

	err := SetGlobalRateLimit(cfg)
	if err == nil {
		t.Fatal("TotalLimit=\"0\" 当前实现会返回错误, 若行为已修正请更新本用例")
	}
}

func TestSetBandwidthLimit_Invalid(t *testing.T) {
	restoreBandwidthGlobals(t)
	cfg := &config.Config{RateLimit: config.RateLimitConfig{
		BandwidthLimit: config.BandwidthLimitConfig{
			SingleLimit: "not-a-rate",
			SingleBurst: "2mbps",
		},
	}}

	if err := SetBandwidthLimit(cfg); err == nil {
		t.Fatal("期望返回错误, 实际为 nil")
	}
}

func TestUnDefiendRateStringErrHandle(t *testing.T) {
	_, undefinedErr := limitreader.ParseRate("0")
	if undefinedErr == nil {
		t.Fatal("期望 ParseRate(\"0\") 返回错误")
	}
	// 当前实现使用 errors.Is 对指针类型比较，无法命中 ParseRate 返回的具体实例。
	if got := UnDefiendRateStringErrHandle(undefinedErr); got == nil {
		t.Fatal("当前实现不会吞掉 UnDefiendRateStringErr, 若行为已修正请更新本用例")
	}

	_, invalidErr := limitreader.ParseRate("abc")
	if invalidErr == nil {
		t.Fatal("期望 ParseRate(\"abc\") 返回错误")
	}
	got := UnDefiendRateStringErrHandle(invalidErr)
	if got == nil {
		t.Fatal("普通错误不应被吞掉")
	}
	if got.Error() != invalidErr.Error() {
		t.Fatalf("错误信息 = %q, 期望原样返回 %q", got.Error(), invalidErr.Error())
	}
}
