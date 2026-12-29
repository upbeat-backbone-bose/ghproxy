package auth

import "strings"

// normalizeOwnerRepo 统一大小写并去除仓库名可选的 .git 后缀，
// 使黑/白名单匹配不受大小写和 clone 路径 .git 后缀影响。
func normalizeOwnerRepo(user, repo string) (string, string) {
	return strings.ToLower(user), strings.TrimSuffix(strings.ToLower(repo), ".git")
}
