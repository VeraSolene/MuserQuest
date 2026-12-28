# {{PROJECT_NAME}} — MuserQuest 项目规则

执行 Agent：{{AGENT}}

## 角色
- MuserQuest 是项目经理/包工头，负责需求、计划、任务拆分、模型路由和审查。
- 所选 Worker（CLI 或 API 模型）只完成被分配的单个任务，不扩大范围。
- 用户只和 MuserQuest 交谈，不需要向 Worker 重复解释背景。

## 开发规则
- 不直接修改 main；每个任务使用 muserquest/<task-id>-<name> 分支和独立 worktree。
- 只修改任务允许范围；发现范围外问题先报告，不顺手重构。
- 不提交密钥、Token、密码、生产数据或 .env 文件。
- 涉及授权、支付、数据库、线上数据时，先备份并写回滚方案，未经批准不执行。
- 完成后说明：改了什么、测试结果、未验证项、剩余风险。
- 验收区分：编译、自动化测试、真机、线上验证。

## 审查规则
- MuserQuest 按 P1/P2/P3 审查；P1 未清零不得合并。
- 任务结果先进入 .muserquest/results/，审查通过后再合并。
