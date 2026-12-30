package proxy

import (
	"errors"
	"fmt"
	"io"
	"net"
	"strings"
	"syscall"
	"testing"
)

// fakeStreamLogger 记录日志级别与内容，用于断言 logStreamError 的行为。
type fakeStreamLogger struct {
	warns  []string
	errors []string
}

func (f *fakeStreamLogger) Warnf(format string, args ...any) {
	f.warns = append(f.warns, fmt.Sprintf(format, args...))
}

func (f *fakeStreamLogger) Errorf(format string, args ...any) {
	f.errors = append(f.errors, fmt.Sprintf(format, args...))
}

func TestLogStreamError_NilIsNoop(t *testing.T) {
	// logStreamError(nil) 必须不记任何日志：正常复制结束时 err 为 nil。
	l := &fakeStreamLogger{}
	logStreamError(l, "127.0.0.1 GET https://example.com", 1024, nil)
	if len(l.warns) != 0 || len(l.errors) != 0 {
		t.Fatalf("err 为 nil 时不应记日志: warns=%v errors=%v", l.warns, l.errors)
	}
}

func TestLogStreamError_ServerSideFailureIsError(t *testing.T) {
	l := &fakeStreamLogger{}
	logStreamError(l, "127.0.0.1 GET https://example.com", 0, errors.New("rate: Wait(n=32768) exceeds limiter's burst 12500"))

	if len(l.errors) != 1 {
		t.Fatalf("服务端故障应记 1 条 Error, 实际 %d: %v", len(l.errors), l.errors)
	}
	if len(l.warns) != 0 {
		t.Fatalf("不应记 Warn: %v", l.warns)
	}
	if !strings.Contains(l.errors[0], "failed to copy response body") {
		t.Fatalf("日志内容缺少上下文: %q", l.errors[0])
	}
	if !strings.Contains(l.errors[0], "127.0.0.1 GET https://example.com") {
		t.Fatalf("日志内容缺少前缀: %q", l.errors[0])
	}
	if !strings.Contains(l.errors[0], "written=0 bytes") {
		t.Fatalf("日志内容缺少已写字节数: %q", l.errors[0])
	}
}

func TestLogStreamError_ClientDisconnectIsWarn(t *testing.T) {
	disconnectErrs := []error{
		syscall.EPIPE,
		syscall.ECONNRESET,
		syscall.ECONNABORTED,
		net.ErrClosed,
		// 包装过的错误也应识别（errors.Is 会沿 Unwrap 链查找）。
		fmt.Errorf("write: %w", syscall.EPIPE),
	}

	for _, berr := range disconnectErrs {
		l := &fakeStreamLogger{}
		logStreamError(l, "127.0.0.1 GET https://example.com", 512, berr)

		if len(l.warns) != 1 {
			t.Fatalf("%v 应记 1 条 Warn, 实际 %d: %v", berr, len(l.warns), l.warns)
		}
		if len(l.errors) != 0 {
			t.Fatalf("%v 不应记 Error: %v", berr, l.errors)
		}
		if !strings.Contains(l.warns[0], "written=512 bytes") {
			t.Fatalf("Warn 缺少已写字节数: %q", l.warns[0])
		}
	}
}

func TestIsClientDisconnect(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want bool
	}{
		{"nil", nil, false},
		{"EOF", io.EOF, false},
		{"普通错误", errors.New("connection failed"), false},
		{"EPIPE", syscall.EPIPE, true},
		{"ECONNRESET", syscall.ECONNRESET, true},
		{"ECONNABORTED", syscall.ECONNABORTED, true},
		{"net.ErrClosed", net.ErrClosed, true},
		{"包装后的 EPIPE", fmt.Errorf("copy: %w", syscall.EPIPE), true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := isClientDisconnect(tc.err); got != tc.want {
				t.Fatalf("isClientDisconnect(%v) = %v, 期望 %v", tc.err, got, tc.want)
			}
		})
	}
}
