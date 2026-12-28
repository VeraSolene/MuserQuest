# Contributing to MuserQuest

感谢你参与 MuserQuest。

## 开发原则
- 跨平台优先：Windows、Linux、macOS 都要能运行；核心为 Go 单文件二进制，路径使用 `path/filepath`，不要写死系统命令。
- 安全优先：不提交密钥；Worker 默认只在任务 worktree 中工作；生产、支付、发布、删除动作需要人工批准。
- 成本优先：默认低档模型，失败后逐级升级；并行只用于独立任务。
- 可审查：每个任务有范围、验收命令、结果文件和日志。

## 本地测试
```bash
go vet ./...
go test ./... -v
```

打包四平台发布包（需要 Go 在 PATH 中）：

```bash
./scripts/package.sh
```

## 提交前检查
- 新增平台相关代码时，说明 Windows/Linux/macOS 的行为差异。
- 新增 Agent 适配器时，提供命令模板、登录方式、沙箱/权限说明和失败处理。
- 更新 `docs/TUTORIAL.md` 和 `CHANGELOG.md`。
