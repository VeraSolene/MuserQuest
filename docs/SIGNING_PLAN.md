# MuserQuest 签名方案

状态：2026-12-29 更新：Release 工作流已接入 GitHub artifact attestations（Sigstore 构建来源证明）。2026-12-28 已决定不做面向用户的预编译包下载，改走官网一键安装脚本，用户无需签名即可使用；Apple/Windows 代码签名仍降为后续可选增强。背景：v0.3.0 未签名二进制已被 macOS Gatekeeper 实机拦截，需手动放行；Windows 未实测，预计有 SmartScreen 提示。

## 0. 已决定方案：一键安装脚本

- 用户在官网复制一条命令（macOS/Linux 用 curl，Windows 用 PowerShell），脚本自动识别平台/架构，从官网或 GitHub Releases 拉取对应平台二进制，强制校验 SHA256 后安装到 `~/.local/bin`，并给出 PATH 修复与 Agent/GitHub 引导。
- 脚本下载不带浏览器隔离标记，因此不触发 Gatekeeper 拦截，用户无需签名放行；Windows 同样走 PowerShell 一键脚本，不再让用户手动下载未签名 exe。脚本拉取的 Windows 二进制本身仍未签名，区别在交付方式，一般不触发 SmartScreen；实际表现未实测，上线后靠用户反馈与 CI 验证，若仍被拦再补 SignPath 免费签名。
- 用户不需要 Go 环境：Go 代码由我们/CI 预编译成各平台二进制，脚本只是下载、校验并安装，用户直接运行 `muserquest` 命令，全程不调用 Go。需要 Go 环境的只有「拉源码自己编译」这条开发者路径。
- 二进制仍由 CI 构建并发布到 GitHub Releases（供脚本拉取和校验），但不作为面向用户的手动下载包推广；源码编译路径保留给开发者。
- 信任措施：脚本开源可审查、HTTPS、版本固定、SHA256 强制校验、官网公布校验和；可选启用 GitHub 构建来源证明。
- Apple 公证与 Windows 签名（SignPath 等）降为正式版可选增强，不再阻塞发布。

## 1. macOS

- 唯一正规路线：加入 Apple Developer Program（99 美元/年），用 Developer ID Application 证书签名（Hardened Runtime + 安全时间戳），提交 Apple 公证（notarytool），把票据装订到分发文件（DMG/PKG）上。免费账号建不了 Developer ID 证书，没有免费替代。
- 公证是自动化扫描，不是 App Review，不需要上架 Mac App Store。
- 注意分发形式：票据只能装订到 DMG/PKG/App 上，裸二进制和 tar.gz 装订不了（Gatekeeper 需联网查票据）。正式版 Mac 包建议改 DMG 或 PKG。
- 临时绕法（预览期可用）：教程写明「系统设置 → 隐私与安全性 → 仍要打开」放行步骤；或提供官网一键安装脚本（curl 下载不带隔离属性，不触发 Gatekeeper），脚本内校验 SHA256。绕法不等于签名，信任靠官网域名和校验和。

## 2. Windows

- 签名不等于立刻无警告：2024 年起 EV 证书也不再即时绕过 SmartScreen，所有签名都要靠下载量积累信誉，同一发布者身份连续签多个版本可继承信誉。
- 选项：
  - **SignPath Foundation（推荐先试）**：为符合条件的开源项目免费签名。条件大致：OSI 许可证（本项目 MIT）、公开仓库、GitHub Actions 自动化构建、已有正式发布版本、维护者开启 MFA、主页发布代码签名政策。证书发布者显示为 SignPath Foundation 而非项目名；每次发布需人工批准。
  - **Azure Artifact Signing**：约 9.99 美元/月，微软推荐的非商店分发路线；但个人开发者仅限美国和加拿大，组织限美/加/欧盟/英国，资格需先确认。
  - **OV 证书**：全球可办，约 150–300 美元/年（Certum 等带云签名的约 209 欧元/年），私钥必须存 HSM/云签名。另有 Certum Open Source 低价证书（约 49 欧元）可作为备选，需核对资格。
  - **EV 证书**：400 美元/年以上且不再即时绕过 SmartScreen，不推荐为此购买。
  - **Microsoft Store（MSIX）**：微软免费重签且无 SmartScreen 警告，但 CLI 工具上架商店的体验与更新节奏不匹配，暂不考虑。

## 3. Linux

无强制签名体系，提供 SHA256 校验和即可；后续可考虑包仓库（Homebrew/apt 等）。

## 4. 推荐方案（分阶段）

1. **预览期（v0.3.x）**：不签名。官网与教程写明 Mac 放行步骤、Windows SmartScreen「更多信息 → 仍要运行」步骤（Windows 未实测，文案标注以实际弹窗为准），每个包附 SHA256。同时提供官网一键安装脚本作为顺滑路径，脚本内强制校验校验和。
2. **正式发布前**：Mac 办 Apple Developer Program（99 美元/年），做 Developer ID 签名 + 公证，Mac 包改 DMG/PKG；Windows 申请 SignPath Foundation 免费签名，申请不过再买 OV 或 Certum Open Source 证书。
3. **长期成本**：约 99 美元/年（Apple）+ 0（Windows 若 SignPath 通过）。

## 5. 开源分发渠道与签名关系

签名只影响「下载预编译二进制」这条路，不同渠道情况不同：

| 渠道 | 是否需要签名 | 用户门槛 |
|---|---|---|
| git clone 源码 + 本地 `go build` | 不需要，本地编译的程序不带隔离属性，Gatekeeper/SmartScreen 一般不拦 | 需要装 Go 工具链，适合开发者 |
| `go install github.com/...` | 不需要，同上本地构建 | 需要 Go 环境 |
| 官网/GitHub 下载预编译包（浏览器下载） | 需要，否则 Mac Gatekeeper 拦截、Windows SmartScreen 警告 | 最低，双击/一条命令，但要手动放行一次 |
| 官网一键安装脚本（curl/PowerShell） | 不触发隔离拦截，脚本内校验 SHA256 | 低，一条命令；信任靠域名+校验和 |
| Homebrew 等包管理器 | 源码构建不需要；cask 预编译包仍可能被拦 | 低，适合开发者 |

结论：开源用户里开发者可以绕开签名问题，但代价是要有 Go 环境；面向普通用户的一键安装体验靠预编译包，签名决定这条路顺不顺。预览期用「预编译包+放行教程+一键脚本」三路并行，难度可接受；正式版补签名把预编译路做顺。另可免费启用 GitHub 构建来源证明（artifact attestations）增强信任。

## 6. 前置条件与顺序

- SignPath 需要公开仓库和已有发布版本，所以顺序是：先建 GitHub 仓库并发布 v0.3.x 预览版 → 申请 SignPath → 后续版本带签名。
- Apple Developer 注册需要双重认证的 Apple 账户和付款方式，由 Vera 本人在官方页面办理；证书私钥保存在她的 Mac 钥匙串，签名在本机或 CI 中用安全存储的证书完成，私钥不进仓库、不发聊天。

## 7. 已接入：GitHub 构建来源证明

- `.github/workflows/release.yml` 在构建完 Release 资产后运行 `actions/attest-build-provenance`，对 `dist/*` 中当前版本的二进制、压缩包和校验和文件生成 GitHub artifact attestation。证明绑定 GitHub Actions 工作流、仓库、提交和构建环境，并由 GitHub 的 OIDC/Sigstore 服务记录。
- 用户可用 GitHub CLI 独立核对：

  ```bash
  gh attestation verify <下载的文件> --repo VeraSolene/MuserQuest
  ```

- 这是构建来源证明，不是 Apple Developer ID 公证或 Windows Authenticode 代码签名；操作系统层面的 Gatekeeper/SmartScreen 提示仍可能存在。安装脚本仍以同源 SHA256 校验下载一致性，不要求用户安装 GitHub CLI。
