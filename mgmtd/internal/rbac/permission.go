package rbac

import (
	"net/http"
	"strings"
)

// Can answers whether a role may perform method+path.
//   - admin:    full access (every method, every path).
//   - operator: all methods on all paths EXCEPT user-management mutations
//     (POST/DELETE under /api/v1/users).
//   - viewer:  read-only — only GET.
//
// Unknown roles deny by default (fail-closed).
func Can(role Role, method, path string) bool {
	switch role {
	case RoleAdmin:
		return true
	case RoleOperator:
		return !isUserManagement(method, path)
	case RoleViewer:
		return strings.EqualFold(method, http.MethodGet)
	default:
		return false
	}
}

// isUserManagement matches any mutation on the /api/v1/users surface, which
// only admins may invoke.
//
// 判据是「非 GET」而不是「POST/DELETE」：PUT /api/v1/users/{name} 能改别人的
// 角色和启用状态，一个 PUT 就能把自己提成 admin。原来策略层放行它，只靠
// handler 里的 requireAdmin 兜底——哪天那行被删掉或改动，就是一条提权路径。
// 策略层自己必须拒，不能依赖下游自守。
func isUserManagement(method, path string) bool {
	// 必须整段匹配：HasPrefix("/api/v1/users") 会把 /api/v1/usersXYZ 也算进来。
	if path != "/api/v1/users" && !strings.HasPrefix(path, "/api/v1/users/") {
		return false
	}
	return !strings.EqualFold(strings.TrimSpace(method), http.MethodGet)
}
