// Package httpx HTTP 层：路由、处理器、统一错误与中间件。
package httpx

import (
	"context"
	"net/http"
	"strings"
)

// route 路由条目。
type route struct {
	method  string
	pattern string
	segs    []string
	handler http.HandlerFunc
}

// Router 轻量路由器：支持 /path/{param} 段匹配。
type Router struct {
	routes []route
}

// NewRouter 创建路由器。
func NewRouter() *Router { return &Router{} }

// Handle 注册路由，模式形如 "POST /api/v1/plans/{id}/tests"。
func (r *Router) Handle(pattern string, h http.HandlerFunc) {
	parts := strings.SplitN(pattern, " ", 2)
	if len(parts) != 2 {
		panic("非法路由模式: " + pattern)
	}
	path := parts[1]
	segs := strings.Split(strings.Trim(path, "/"), "/")
	r.routes = append(r.routes, route{method: parts[0], pattern: path, segs: segs, handler: h})
}

// paramKey 路径参数 context key。
type paramKey struct{}

// Params 从请求上下文取路径参数。
func Params(ctx context.Context) map[string]string {
	if v, ok := ctx.Value(paramKey{}).(map[string]string); ok {
		return v
	}
	return map[string]string{}
}

// ServeHTTP 实现 http.Handler。
func (r *Router) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	segs := strings.Split(strings.Trim(req.URL.Path, "/"), "/")
	for _, rt := range r.routes {
		if rt.method != req.Method || len(rt.segs) != len(segs) {
			continue
		}
		params := map[string]string{}
		matched := true
		for i, seg := range rt.segs {
			if strings.HasPrefix(seg, "{") && strings.HasSuffix(seg, "}") {
				params[seg[1:len(seg)-1]] = segs[i]
				continue
			}
			if seg != segs[i] {
				matched = false
				break
			}
		}
		if matched {
			ctx := context.WithValue(req.Context(), paramKey{}, params)
			rt.handler(w, req.WithContext(ctx))
			return
		}
	}
	writeError(w, req, errNotFoundRoute)
}
