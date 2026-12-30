package proxy

import (
	"errors"
	"fmt"
	"ghproxy/config"
	"math"

	"github.com/WJQSERVER-STUDIO/go-utils/limitreader"
	"golang.org/x/time/rate"
)

var (
	bandwidthLimit rate.Limit
	bandwidthBurst rate.Limit
)

// minBurstBytes 是限速令牌桶容量的下限（字节）。
//
// 响应体由 touka 的 WriteStream / SetBodyStream 转交 iox.Copy 复制，
// iox 的 copyBuffer 使用 32KB 缓冲；限速读取器每次按 len(p)=32768 向令牌桶申请令牌，
// 而 x/time/rate 的 WaitN 在 n > burst 时直接返回错误。
// 结果是 burst 小于 32KB 时，响应体一个字节也传不出去（实测 wrote=0）。
const minBurstBytes = 32 * 1024

// 配置字段名，用于把配置错误定位到具体配置项。
const (
	fieldTotalLimit  = "rateLimit.bandwidthLimit.totalLimit"
	fieldTotalBurst  = "rateLimit.bandwidthLimit.totalBurst"
	fieldSingleLimit = "rateLimit.bandwidthLimit.singleLimit"
	fieldSingleBurst = "rateLimit.bandwidthLimit.singleBurst"
)

// parseRateField 解析一个速率字段，错误信息里带上字段名。
//
// allowUnlimited 为 true 时（限速字段）说明不限速应写成 "-1"；
// 为 false 时（burst 字段）说明 burst 必须是具体字节数。
func parseRateField(field, value string, allowUnlimited bool) (rate.Limit, error) {
	limit, err := limitreader.ParseRate(value)
	if err == nil {
		return limit, nil
	}

	// ParseRate 对字面量 "0" 返回 UnDefiendRateStringErr（库约定 "-1" 才是不限速）。
	var undefined *limitreader.UnDefiendRateStringErr
	if errors.As(err, &undefined) {
		if allowUnlimited {
			return 0, fmt.Errorf("%s: %w（不限速请用 %q）", field, err, limitreader.UnlimitedRateString)
		}
		return 0, fmt.Errorf("%s: %w（令牌桶容量必须是具体字节数，如 %q）", field, err, "32kb")
	}

	return 0, fmt.Errorf("%s: %w", field, err)
}

// validateBurst 校验 burst（令牌桶容量，单位字节）。
//
//   - 不接受 "-1"：rate.Inf 无法安全转成 int（会变成 int64 最小值），
//     令牌桶容量必须是一个具体字节数。
//   - 对应 limit 为有限值时不得小于 minBurstBytes：限速读取按 32KB 缓冲申请令牌，
//     burst 更小会直接失败。
//   - 对应 limit 为 "-1"（不限速）时 burst 不生效（库会忽略它），不做下限校验。
//
// 比较用浮点进行：rate.Limit 是 float64，浮点转整型越界的结果由实现决定
// （amd64 给 int64 最小值、arm64 饱和到最大值），先用浮点比较可避免
// 同一份配置在不同架构上结论相反；超出 int 表示范围的取值直接拒绝，
// 保证后续 int(burst) 的转换一定有定义。
func validateBurst(field string, limit, burst rate.Limit) error {
	if burst == rate.Inf {
		return fmt.Errorf("%s: 不支持 %q（令牌桶容量必须是具体字节数，如 %q）",
			field, limitreader.UnlimitedRateString, "32kb")
	}
	if limit == rate.Inf {
		return nil
	}
	if burst < rate.Limit(minBurstBytes) {
		return fmt.Errorf("%s: %g 字节小于下限 %d 字节（32KB）；限速读取用 32KB 缓冲申请令牌，burst 更小会导致响应体完全无法传输",
			field, float64(burst), minBurstBytes)
	}
	// float64(math.MaxInt) 会舍入到 2^63，所以用 >= 判断：
	// 任何 >= 2^63 的取值转成 int 都会越界（结果由实现决定）。
	if burst >= rate.Limit(math.MaxInt) {
		return fmt.Errorf("%s: %g 字节超出 int 表示范围；令牌桶容量必须能装进 int",
			field, float64(burst))
	}
	return nil
}

// parseGlobalLimits 解析并校验全局限速的两个字段。
func parseGlobalLimits(bw config.BandwidthLimitConfig) (totalLimit, totalBurst rate.Limit, err error) {
	totalLimit, err = parseRateField(fieldTotalLimit, bw.TotalLimit, true)
	if err != nil {
		return
	}
	totalBurst, err = parseRateField(fieldTotalBurst, bw.TotalBurst, false)
	if err != nil {
		return
	}
	err = validateBurst(fieldTotalBurst, totalLimit, totalBurst)
	return
}

// parseSingleLimits 解析并校验单连接限速的两个字段。
func parseSingleLimits(bw config.BandwidthLimitConfig) (singleLimit, singleBurst rate.Limit, err error) {
	singleLimit, err = parseRateField(fieldSingleLimit, bw.SingleLimit, true)
	if err != nil {
		return
	}
	singleBurst, err = parseRateField(fieldSingleBurst, bw.SingleBurst, false)
	if err != nil {
		return
	}
	err = validateBurst(fieldSingleBurst, singleLimit, singleBurst)
	return
}

// SetGlobalRateLimit 按配置设置全局限速与单连接限速。
//
// 任何非法配置都在这里 fail-closed：返回带字段名的错误，
// 调用方（main.InitReq）会打印错误并以退出码 1 结束进程。
func SetGlobalRateLimit(cfg *config.Config) error {
	if !cfg.RateLimit.BandwidthLimit.Enabled {
		limitreader.SetGlobalRateLimit(rate.Inf, 0)
		// 关闭时同时清掉包级单连接限速，避免留下上一次配置的陈旧值。
		bandwidthLimit, bandwidthBurst = rate.Inf, 0
		return nil
	}

	bw := cfg.RateLimit.BandwidthLimit
	totalLimit, totalBurst, err := parseGlobalLimits(bw)
	if err != nil {
		return err
	}
	singleLimit, singleBurst, err := parseSingleLimits(bw)
	if err != nil {
		return err
	}

	limitreader.SetGlobalRateLimit(totalLimit, int(totalBurst))
	bandwidthLimit = singleLimit
	bandwidthBurst = singleBurst
	return nil
}

// SetBandwidthLimit 只设置单连接限速（全局限速不受影响）。
// 与 SetGlobalRateLimit 一致：Enabled 为 false 时把单连接限速复位为不限速。
func SetBandwidthLimit(cfg *config.Config) error {
	if !cfg.RateLimit.BandwidthLimit.Enabled {
		bandwidthLimit, bandwidthBurst = rate.Inf, 0
		return nil
	}
	singleLimit, singleBurst, err := parseSingleLimits(cfg.RateLimit.BandwidthLimit)
	if err != nil {
		return err
	}
	bandwidthLimit = singleLimit
	bandwidthBurst = singleBurst
	return nil
}
