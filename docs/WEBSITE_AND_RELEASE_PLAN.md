# MuserQuest 官网与开源发布计划

> **2026-12-28 更新（superseded）**：Vera 决定删除全部附加社区功能（邀请码广场/一键分发/Muse 空间/资讯/教程/政策页），不再使用数据库；官网为纯产品站，只保留 MuserQuest 介绍、安装与使用方法（首页 + /docs/，中英双语，纯静态，无 D1/Turnstile/Functions）。下文社区功能与相关发布计划为历史记录，已被本条取代，不再执行。

官网：https://muser.quest
当前版本：v0.4.0（Go 单文件版；纯本地 JSON+Git、已移除 GitHub 集成；Worker 扩展为 Codex/Claude/Gemini/OpenCode CLI 型 + DeepSeek/GLM/Kimi/Qwen/自定义 API 型，2026-12-28 完成，19 项测试通过）
状态：规划阶段，尚未公开仓库、尚未部署官网、尚未完成 Mac/Windows 实机验证。

## 1. 定位

一句话定位：

> MuserQuest 是跨平台智能体项目经理工作流：用户只和MuserQuest 交谈，Codex / Claude 作为 Worker 在独立 Git worktree 中执行，任务按复杂度路由模型，完成后统一审查。

目标用户：

- 同时使用 Muse、Codex、Claude 等 Agent 的开发者
- 不想在多个 Agent 之间来回切换、重复说明背景的人
- 关心 Token 成本、代码审查、安全边界和跨平台协作的独立开发者与小团队

核心卖点：

1. 单入口：用户只和MuserQuest 交谈。
2. 先分析后开发：可行性 → 需求 → UI/UX → 计划 → 派工 → 审查。
3. 模型路由：简单任务不用高档模型，失败后逐级升级。
4. 安全隔离：任务分支、独立 worktree、允许范围强制检查、验收命令、结果日志。
5. 跨平台：Windows、Linux、macOS；Codex CLI / Claude CLI 可选。

非目标（首版不承诺）：

- 不做云端托管 Agent 平台。
- 不替用户保存密码、Token、API Key。
- 不自动执行生产部署、支付、发布、删除和数据库迁移。
- 不保证所有 Agent 桌面端都能自动派工；自动派工以 CLI 为准。

## 2. 推荐发布路线

### 阶段 A：发布前验证（必须先完成）

- [x] Mac 实机安装 v0.2.2，运行 `muserquest doctor`（2026-12-28 通过：macOS 25.6.0 / Python 3.15.3 / Git 2.98.0 / Codex CLI 0.180.0；GitHub CLI、Claude CLI 未安装不阻塞；PATH 需手动补 `~/.local/bin`）
- [x] Mac 真实 Codex 任务全流程：init 本地项目 → enqueue → run-once → 结果审查（2026-12-28 通过：任务 20261228055235-72f19e，gpt-6.2-sol/low，status=needs_review，验收 exit_code=0，changed_files 仅 HELLO.md，scope_violations 为空，main 未被改动）
- [x] 结果报告改进：diff_stat 已能统计未跟踪新文件（v0.3.0，模拟安装验证 `HELLO.md | 1 + (new file)`）
- [ ] Windows 实机安装 v0.2.2，运行 `muserquest doctor`
- [ ] 重新打包：已完成，v0.3.0 Go 版四平台包（darwin-arm64/amd64、windows-amd64、linux-amd64）含校验和；旧 v0.2.2 包保留在 dist/
- [x] Mac 实机复验 v0.3.0 Go 版（2026-12-28 通过：arm64 安装/doctor/--version，Gatekeeper 放行后正常；真实 Codex 任务 needs_review、验收 exit 0、仅 HELLO_GO.md、diff_stat 显示新文件；旧 Python 版项目兼容，status 显示 2 条结果）
- [ ] Windows 实机复验 v0.3.0 Go 版：Vera 无 Windows 电脑，2026-12-28 决定先假设通过并继续推进；但记录上仍属未验证（install.ps1、SmartScreen、Task Scheduler、cmd 验收命令未实测），对外文案不得声称已实机验证。替代验证：GitHub 建仓后 CI 的 windows-latest 矩阵跑 vet/test/build，后续可加 install.ps1 模拟安装步骤
- [x] 签名方案已定（2026-12-28）：不做面向用户的预编译包下载，改官网一键安装脚本（脚本拉取二进制+SHA256 校验，不触发 Gatekeeper），用户无需签名；Apple 公证/Windows 签名降为正式版可选增强，见 docs/SIGNING_PLAN.md
- [x] 安装体验改进：PATH 缺失时安装脚本打印可直接复制的修复命令（v0.3.0 已实现，待实机确认）
- [ ] 至少跑通一个真实 Codex 任务：入队 → worktree → 修改 → 验收 → 结果审查
- [ ] 检查仓库中无密钥、无个人路径、无未授权素材
- [x] README 去个人化：已改为通用“用户 / MuserQuest”，不保留 Cola 示例
- [x] 已补充英文 README（README.en.md）；官网首版中英双语
- [ ] 确认 LICENSE 版权主体写法

### 阶段 B：GitHub 仓库

已决定：使用维护者个人 GitHub 账号。推荐仓库名：`muserquest`。

仓库设置：

- 默认分支：`main`
- 分支保护：禁止直接推送 main，要求 PR、CI 通过、至少一次审查
- Issues：开启 Bug / Feature / Question 模板
- Discussions：可选，首版可先不开，避免维护负担
- Releases：每个版本附 tar.gz、zip、SHA256SUMS、更新日志
- Topics：`ai-agent`、`codex`、`claude`、`developer-tools`、`workflow`、`git-worktree`、`token-optimization`
- About：填写官网 https://muser.quest 和一句话定位

已决定首个公开版本用 `v0.3.0` 预览版，不直接叫 1.0：完成实机验证、README 去个人化、英文摘要和官网首版后再发布。

### 阶段 C：官网首版

推荐技术：Astro + Starlight，或 VitePress。理由：静态站、Markdown 文档复用、部署便宜、SEO 友好、维护成本低。

已决定：官网托管使用 Cloudflare Pages。理由：免费额度足够、全球 CDN、自定义域名和 HTTPS 简单、与域名 DNS 可统一管理。

官网信息架构：

```text
/                 首页：一句话定位、流程图、安装命令、GitHub 入口
/docs             文档首页
/docs/quickstart  快速开始：安装、doctor、init、第一个任务
/docs/workflow    工作流：关卡、派工、审查、并行规则
/docs/model-routing 模型路由与 Token 节约
/docs/security    安全模型与边界
/docs/faq         常见问题
/releases         版本与下载
/changelog        更新日志
```

首页首屏文案草案：

```text
MuserQuest
让一个 Agent 当项目经理，其他 Agent 安心干活。

你只提出需求。MuserQuest 负责可行性、需求、UI/UX、计划、模型路由、派工和审查；Codex / Claude 在独立 worktree 中执行。
```

首页模块：

1. Hero：定位、安装命令、GitHub 按钮、文档按钮
2. 痛点：来回切换、重复说明、模型乱用、并行冲突、审查缺失
3. 工作流图：需求 → 分析 → 计划 → 派工 → 执行 → 审查 → 合并
4. 模型路由表：Luna/Terra/Sol/Astra 分档
5. 安全边界：worktree、allowed_paths、验收、密钥不入库
6. 跨平台：Windows / Linux / macOS，Codex / Claude
7. 快速开始：三条命令
8. 开源与社区：GitHub、Issues、Contributing、License

### 阶段 D：域名与 DNS

- [x] 域名注册商：GoDaddy（域名 Muser.Quest）
- [ ] 推荐把 DNS 托管切到 Cloudflare（注册商仍保留 GoDaddy，只在 GoDaddy 改 Nameserver），这样根域名 muser.quest 可直接绑定 Cloudflare Pages 并自动 HTTPS；若 DNS 留在 GoDaddy，www 可用 CNAME，但根域名绑定 Pages 会受限
- [ ] `muser.quest` 指向官网托管
- [ ] `www.muser.quest` 跳转到根域名
- [ ] 开启 HTTPS，强制 HTTPS
- [ ] 配置邮箱相关记录时再加 MX/SPF/DKIM/DMARC；首版不急
- [ ] 预留子域名：`docs.muser.quest`、`api.muser.quest`、`status.muser.quest`，首版可不用

### 阶段 E：发布传播

- GitHub Release：v0.3.0 预览版
- README 顶部放官网、文档、下载、CI 徽章
- 写一篇中文发布说明：为什么做、解决什么问题、如何安装、当前限制
- 可选英文版发布说明，面向 GitHub / Hacker News / Reddit
- 收集反馈：安装失败、Agent 连接、Windows 路径、模型路由建议

## 3. 发布检查清单

### 代码与安全

- [ ] 7 项以上自动化测试通过，CI 三平台通过
- [ ] 密钥扫描通过
- [ ] 安装脚本不自动提交已有目录全部文件
- [ ] 任务 id、allowed_paths、验收命令安全边界有测试覆盖
- [ ] 卸载脚本不删除用户项目
- [ ] 发布包包含 LICENSE、教程、更新日志和校验和

### 文档

- [ ] README 中文完整，英文摘要完整
- [ ] 教程与当前命令一致：`muserquest`
- [ ] 官网链接统一为 https://muser.quest
- [ ] 明确当前限制：Mac/Windows 实机验证状态、桌面端与 CLI 区别
- [ ] 安全说明明确：任务文件和验收命令会在本机执行

### 社区

- [ ] CONTRIBUTING、SECURITY、Issue 模板、PR 模板
- [ ] Code of Conduct 可选，公开后建议补
- [ ] 维护者响应预期：不承诺实时支持，安全问题优先

## 4. 已决策事项

1. GitHub：使用个人账号，仓库名建议 `muserquest`。
2. 官网托管：Cloudflare Pages。
3. 官网首版：中英双语。
4. README：完全通用化，不保留 Cola 示例；已提供中文 README 与英文 README.en.md。
5. 域名注册商：GoDaddy；DNS 推荐切到 Cloudflare 托管。
6. 首个公开版本：v0.3.0 预览版；收集真实安装反馈后再规划 v1.0.0。

## 5. 推荐下一步

推荐顺序：

1. 先完成 Mac/Windows 实机验证，修掉安装问题。
2. README 已去个人化并补充英文版；准备公开仓库。
3. 建 GitHub 私有仓库先推送，CI 跑通后再转公开。
4. 用 Astro/Starlight 或 VitePress 建中英双语官网首版，部署到 Cloudflare Pages 并绑定 muser.quest。
5. 发布 v0.3.0 预览版，收集反馈后再规划 v1.0.0。

## 6. 官网社区功能（2026-12-28 新增需求）

除 MuserQuest 介绍、使用方法与 GitHub 仓库地址外，官网增加 Muse 社区功能，详细规格见 `docs/WEBSITE_FEATURES_SPEC.md`：

1. 邀请码一键分发：一次填写，先发本站广场，再按渠道生成文案或 Muse 提示词，由用户在自己的 Muse 中配合逐站登录发布；提示词内置合规约束（先查站规、用户确认后发布、不绕过验证码/风控、同一站只发一次）。
2. 邀请码广场：按最新发布时间排序，一键复制，举报失效、去重防刷榜、过期归档。
3. Muse 空间：合规来源自动聚合（待审后发布）+ 用户手动上传（创建提示词、名称、简介、截图）；一键复制提示词复刻，按作者原提示词/社区已验证/本站已验证标注，不承诺 100% 完美复刻。
4. Muse 资讯：官方源自动拉取，第三方只收标题摘要与原文链接并标注未经官方确认。
5. Muse 教程：手机端/桌面端安装与等候名单排查，只走官方渠道，不提供 VPN、不教伪造地区或身份。

架构影响：官网由纯静态站升级为 Cloudflare Pages + Workers/Pages Functions + D1 + R2 + Turnstile + Cron。2026-12-28 已决定五个功能首版全部上线，v0.3.0 预览版可因此推迟；内部开发顺序见规格文档第 11 节。登录已决定为混合方案：邀请码免登录提交，Muse 空间邮箱登录；邀请码禁止售卖、只允许免费分享；品牌以 MuserQuest 为主，社区功能做子栏目。待决定：审核投入（已有默认方案）。

> 开源范围（2026-12-28 Vera 决定）：仅 MuserQuest 核心源码开源（GitHub 仓库内容）；官网与社区功能代码不开源，website/ 已加入 .gitignore，不得提交到公开仓库。
