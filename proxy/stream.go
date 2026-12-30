package proxy

import (
	"errors"
	"fmt"
	"net"
	"syscall"

	"github.com/infinite-iroha/touka"
)

// streamLogger 是 touka.Context 的日志接口子集，便于测试时替换。
type streamLogger interface {
	Warnf(format string, args ...any)
	Errorf(format string, args ...any)
}

// isClientDisconnect 判断复制错误是否由客户端断开连接造成。
//
// 客户端中断下载是常态（用户取消、页面关闭、网络抖动），
// 不应与"上游中断 / 限速配置错误"这类服务端故障同级告警。
func isClientDisconnect(err error) bool {
	if err == nil {
		return false
	}
	return errors.Is(err, syscall.EPIPE) ||
		errors.Is(err, syscall.ECONNRESET) ||
		errors.Is(err, syscall.ECONNABORTED) ||
		errors.Is(err, net.ErrClosed)
}

// streamLogPrefix 生成一次流式复制的日志前缀（客户端 IP、方法、上游地址、UA、协议）。
func streamLogPrefix(c *touka.Context, upstream string) string {
	return fmt.Sprintf("%s %s %s %s %s", c.ClientIP(), c.Request.Method, upstream, c.UserAgent(), c.Request.Proto)
}

// logStreamError 记录响应体复制失败。
//
// 状态码在复制之前就已经写出（c.Status），此时无法再改成错误状态码，
// 追加错误页只会污染已经发送出去的响应体，因此这里只记日志。
//
// 客户端断开连接记 Warn（常态），其余（上游中断、限速配置错误等）记 Error。
func logStreamError(c streamLogger, prefix string, written int64, err error) {
	if err == nil {
		return
	}
	if isClientDisconnect(err) {
		c.Warnf("%s failed to copy response body: %v (written=%d bytes)", prefix, err, written)
		return
	}
	c.Errorf("%s failed to copy response body: %v (written=%d bytes)", prefix, err, written)
}
