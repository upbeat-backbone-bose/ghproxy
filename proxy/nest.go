package proxy

import (
	"bufio"
	"fmt"
	"ghproxy/config"
	"io"
	"strings"

	"github.com/infinite-iroha/touka"
)

func EditorMatcher(rawPath string, cfg *config.Config) (bool, error) {
	// 匹配 "https://github.com"开头的链接
	if strings.HasPrefix(rawPath, "https://github.com") {
		return true, nil
	}
	// 匹配 "https://raw.githubusercontent.com"开头的链接
	if strings.HasPrefix(rawPath, "https://raw.githubusercontent.com") {
		return true, nil
	}
	// 匹配 "https://raw.github.com"开头的链接
	if strings.HasPrefix(rawPath, "https://raw.github.com") {
		return true, nil
	}
	// 匹配 "https://gist.githubusercontent.com"开头的链接
	if strings.HasPrefix(rawPath, "https://gist.githubusercontent.com") {
		return true, nil
	}
	// 匹配 "https://gist.github.com"开头的链接
	if strings.HasPrefix(rawPath, "https://gist.github.com") {
		return true, nil
	}
	if cfg.Shell.RewriteAPI {
		// 匹配 "https://api.github.com/"开头的链接
		if strings.HasPrefix(rawPath, "https://api.github.com") {
			return true, nil
		}
	}
	return false, nil
}

// 匹配文件扩展名是sh的rawPath
func MatcherShell(rawPath string) bool {
	return strings.HasSuffix(rawPath, ".sh")
}

// LinkProcessor 是一个函数类型，用于处理提取到的链接。
type LinkProcessor func(string) string

// 自定义 URL 修改函数
func modifyURL(url string, host string, cfg *config.Config) string {
	// 去除url内的https://或http://
	matched, err := EditorMatcher(url, cfg)
	if err != nil {
		return url
	}
	if matched {
		var u = url
		u = strings.TrimPrefix(u, "https://")
		u = strings.TrimPrefix(u, "http://")
		return "https://" + host + "/" + u
	}
	return url
}

// processLinks 处理链接，返回包含处理后数据的 io.Reader。
// 错误通过 pipeWriter.CloseWithError 传递给 reader；goroutine 内只使用局部变量，避免与返回值竞态。
func processLinks(input io.ReadCloser, host string, cfg *config.Config, c *touka.Context) (io.Reader, int64, error) {
	pipeReader, pipeWriter := io.Pipe()

	go func() {
		var writeErr error

		defer func() {
			if pipeWriter != nil { // 确保 pipeWriter 关闭，即使发生错误
				if writeErr != nil {
					if closeErr := pipeWriter.CloseWithError(writeErr); closeErr != nil {
						c.Errorf("pipeWriter close with error failed: %v, original error: %v", closeErr, writeErr)
					}
				} else {
					if closeErr := pipeWriter.Close(); closeErr != nil {
						c.Errorf("pipeWriter close failed: %v", closeErr)
						if writeErr == nil {
							writeErr = closeErr
						}
					}
				}
			}
		}()

		defer func() {
			if err := input.Close(); err != nil {
				c.Errorf("input close failed: %v", err)
			}
		}()

		bufReader := bufio.NewReader(input)
		bufWriter := bufio.NewWriterSize(pipeWriter, 4096) // 使用 pipeWriter

		//确保writer关闭
		defer func() {
			if flushErr := bufWriter.Flush(); flushErr != nil {
				c.Errorf("writer flush failed %v", flushErr)
				// 如果已经存在错误，则保留。否则，记录此错误。
				if writeErr == nil {
					writeErr = flushErr
				}
			}
		}()

		// 改写并写出单行内容
		writeLine := func(line string) error {
			// 替换所有匹配的 URL
			modifiedLine := urlPattern.ReplaceAllStringFunc(line, func(originalURL string) string {
				return modifyURL(originalURL, host, cfg)
			})

			if _, err := bufWriter.WriteString(modifiedLine); err != nil {
				return fmt.Errorf("写入文件错误: %w", err)
			}
			return nil
		}

		// 使用正则表达式匹配 http 和 https 链接
		for {
			line, readErr := bufReader.ReadString('\n')
			if readErr != nil {
				if readErr == io.EOF {
					// 文件末尾可能没有换行符, 这一行不能丢
					if line != "" {
						if err := writeLine(line); err != nil {
							writeErr = err
							return
						}
					}
					break // 文件结束
				}
				writeErr = fmt.Errorf("读取行错误: %v", readErr)
				return
			}

			if err := writeLine(line); err != nil {
				writeErr = err
				return
			}
		}

		// 在返回之前，再刷新一次 (虽然 defer 中已经有 flush，但这里再加一次确保及时刷新)
		if flushErr := bufWriter.Flush(); flushErr != nil {
			if writeErr == nil { // 避免覆盖之前的错误
				writeErr = flushErr
			}
			return
		}
	}()

	return pipeReader, 0, nil // error 由 Goroutine 通过 pipeWriter.CloseWithError 传递
}
