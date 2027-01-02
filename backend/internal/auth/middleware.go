// 模块职责：登录态中间件（RequireAuth/Middleware）、context 中 userID 的注入与读取、
// fc_token 会话 cookie 的写入与清除，以及 sub 的 UUID 格式校验。
// 调用链路：cmd/api/main.go 用 RequireAuth 包裹需登录路由 → Parse（jwt.go）验签 →
// WithUserID 注入 context → 下游 handler 经 UserIDFromContext 取用户；
// handler.go 的 issueCookie/Logout/Session 调用 Set/ClearTokenCookie。
// 关键不变量 / 安全边界：身份只来自验签通过的 HttpOnly cookie，绝不信任 X-User-ID 等
// 可伪造请求头；sub 必须是 UUID，脏 claims 在中间件层拦截、不进入 SQL；
// cookie 全生命周期 HttpOnly + SameSite=Lax，生产环境叠加 Secure。

package auth

import (
	"context"
	"net/http"
	"time"

	"forkcraft/backend/internal/httpx"
)

// contextKey 用私有类型而非裸 string 作 context key，避免与其他包的键碰撞/被外部覆写。
type contextKey string

const userIDKey contextKey = "auth_user_id"

func WithUserID(ctx context.Context, userID string) context.Context {
	return context.WithValue(ctx, userIDKey, userID)
}

func UserIDFromContext(ctx context.Context) (string, bool) {
	id, ok := ctx.Value(userIDKey).(string)
	return id, ok && id != ""
}

// RequireAuth is the explicit route guard for authenticated endpoints.
// 语义化别名：路由注册处用 RequireAuth 表达"该路由必须登录"，实现与 Middleware 相同。
func RequireAuth(secret []byte) func(http.Handler) http.Handler {
	return Middleware(secret)
}

// Middleware authenticates requests exclusively from the fc_token HttpOnly cookie.
// Forgeable headers such as X-User-ID are never trusted.
// 步骤：取 cookie → Parse 验签/验期 → 校验 sub 为 UUID → 注入 userID 到 context。
// 任一环节失败统一 401，不向客户端区分"无 cookie/签名错/已过期"（避免泄漏凭证状态）。
// 注意本中间件不查 DB：用户是否存在由下游 handler 回查（如 Me/Session），
// 保证鉴权路径零额外查询、可高频调用。
func Middleware(secret []byte) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			reqID := httpx.RequestIDFromContext(r.Context())

			cookie, err := r.Cookie(CookieName)
			if err != nil || cookie.Value == "" {
				httpx.WriteError(w, http.StatusUnauthorized, httpx.CodeUnauthorized, reqID)
				return
			}

			claims, err := Parse(secret, cookie.Value, time.Now())
			if err != nil || !isUUID(claims.Sub) {
				httpx.WriteError(w, http.StatusUnauthorized, httpx.CodeUnauthorized, reqID)
				return
			}

			next.ServeHTTP(w, r.WithContext(WithUserID(r.Context(), claims.Sub)))
		})
	}
}

// SetTokenCookie 写会话 cookie。各 flag 的意图：
// HttpOnly——JS 读不到，XSS 无法直接窃取 JWT；Secure——生产环境仅经 HTTPS 传输；
// SameSite=Lax——跨站子请求/表单 POST 不携带（缓解 CSRF），顶级导航跳转仍保留登录态；
// Path=/——全站可用。MaxAge 由调用方传入并与 JWT TTL 对齐。
func SetTokenCookie(w http.ResponseWriter, token string, maxAgeSeconds int, secure bool) {
	http.SetCookie(w, &http.Cookie{
		Name:     CookieName,
		Value:    token,
		Path:     "/",
		MaxAge:   maxAgeSeconds,
		HttpOnly: true,
		Secure:   secure,
		SameSite: http.SameSiteLaxMode,
	})
}

// ClearTokenCookie 删除会话 cookie：MaxAge=-1 与 Expires 置纪元时间双保险，
// 兼容不同浏览器对删除语义的实现差异；其余 flag 与写入时一致，确保覆盖同一条 cookie。
func ClearTokenCookie(w http.ResponseWriter, secure bool) {
	http.SetCookie(w, &http.Cookie{
		Name:     CookieName,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		Expires:  time.Unix(0, 0),
		HttpOnly: true,
		Secure:   secure,
		SameSite: http.SameSiteLaxMode,
	})
}

// isUUID 校验 claims.Sub 的 8-4-4-4-12 十六进制格式：
// 下游 SQL 使用 $1::uuid 强转，提前拦截非法 sub 可把 500（DB cast 报错）收敛为 401。
func isUUID(s string) bool {
	if len(s) != 36 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch i {
		case 8, 13, 18, 23:
			if c != '-' {
				return false
			}
		default:
			if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')) {
				return false
			}
		}
	}
	return true
}
