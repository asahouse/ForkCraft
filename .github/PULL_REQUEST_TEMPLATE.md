## 变更摘要
- 关联 Issue：`#`
- 关联 SPEC：`SPEC-XX`

## RFC-2119 自检清单（合并前必勾）
- [ ] `frontend/`（Nuxt 3）未引入数据库连接、积分扣减、上游 LLM 直连或服务端 BYOK 密钥存储
- [ ] Nginx `/api/` 直连 `go-api:8080` 且关闭 `proxy_buffering off`
- [ ] 未在任何日志、数据库或报错堆栈中记录 `X-BYOK-Api-Key` / `X-BYOK-Config`
- [ ] HTML 沙盒严格保持 `sandbox="allow-scripts allow-forms allow-popups"`（不含 `allow-same-origin`）且 CSP 含 `connect-src 'none'`
- [ ] 积分余额变动使用整型并在 PG 事务内 `SELECT ... FOR UPDATE` 锁行

## 本地验证结果
- [ ] `go vet ./...` / `go test ./...` / `go build`
- [ ] `npm run build`（frontend）
- [ ] `docker compose -f deploy/docker-compose.yml config --quiet`
