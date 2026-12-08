package server

import (
	"net/http"

	"github.com/jimwong/router-re/mgmtd/internal/docsync"
)

// ---------- p126: 文档收口终审 ----------
//
// GET /api/v1/docs/consistency
// 实时核查 remaining-work.md 的「已清零」表是否覆盖 p99-p124 全部批次、
// 对比文档逐项表是否还残留过期 ❌、CHANGELOG-20261029.md 是否记录到 p124。
//
// 可选参数 root=<仓库根>，不给则从当前工作目录向上定位。生产上 mgmtd 的 cwd
// 不一定是仓库根，所以定位失败要明确报错，不能静默返回「一致」。

const (
	errDocsRootNotFound = 13023
	errDocsAuditFailed  = 13024
)

func (s *Server) handleGetDocsConsistency(w http.ResponseWriter, r *http.Request) {
	root := r.URL.Query().Get("root")
	if root == "" {
		found, err := docsync.FindRepoRoot("")
		if err != nil {
			writeJSON(w, 500, errBody(errDocsRootNotFound,
				"找不到仓库根（含 docs/remaining-work.md 的目录）",
				sanitizeErrText(err.Error())+"；可用 ?root=/path/to/router-re 显式指定"))
			return
		}
		root = found
	}

	rep, err := docsync.Audit(root)
	if err != nil {
		writeJSON(w, 500, errBody(errDocsAuditFailed, "文档核查失败", sanitizeErrDetail(err)))
		return
	}
	writeJSON(w, 200, rep)
}
