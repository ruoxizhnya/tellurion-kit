---
status: active
last-verified: 2026-11-13
verified-by: 2026-11-13 `KIT-COVERAGE-FLOOR` 收口 ✅——本机全量实测 **86.4%**，CI 门 = 实测 - 5 点 = **81%**（`go tool cover -func` 语句加权）；破坏验证：删 `tools/check_surface_freeze/main_test.go` ⇒ **77%** 门红 EXIT=1，还原 ⇒ 86.4% EXIT=0；`AGENTS.md` §2 已写明阈值与来源；原文与施工记录移入归档。此前：2026-11-13 五角审查档 4 立单（只立单不施工）——新立 `KIT-COVERAGE-FLOOR`；此前：2026-11-12 库存三单全部收口——KIT-DEP-SECURITY-BUMP（govulncheck EXIT=0 / 破坏验证真做真还原 / 发版 `v0.4.0`）、KIT-SURFACE-FREEZE（导出面基线 272 行 / 两向破坏验证 / CI 接线）、KIT-REQUESTID-STDLIB（stdlib 中间件 4 条单测 / 删透传即红 / 发版 `v0.5.0`）；同日台账卫生批次将三条原文逐字移入归档并补检索索引行；此前 2026-11-11 全面审查 W7 台账立单（A5 授权）——新立 3 条六字段单，证据坐标引 ODR-069/072（`tellurion-docs:docs/archive/odr/`）；`KIT-DEP-SECURITY-BUMP` 是 `tellurion:X-DEP-BUMP-CONSUMERS` 的前置
---

# TASKS — tellurion-kit 未完成项

> **归档说明（2026-11-11）**：本文件已瘦身为「只装未做的事」。2026-11-10 及以前已收口（✅）的任务原文、施工记录、验收输出与破坏验证，已逐字移入 [`docs/archive/tasks-archive-2026-11.md`](archive/tasks-archive-2026-11.md)；该文件顶部有「检索索引」表（ID / 标题 / 收口日期 / commit / 证据链接）。检索：`grep -n "<任务ID或commit>" docs/archive/tasks-archive-2026-11.md`。
>
> 状态：`⬜ 待做` / `🔶 进行中` / `⛔ 阻塞（有未解除前置）` / `⏸ 挂起（外部依赖或已裁决暂不实施；**不计入开放项**，重开须另立单并满足该条「重开条件」）` / `✅ 完成（附日期，随即移入归档）`

## 一、未做 / 挂起 / 外部依赖

**活跃层无开放项**（2026-11-13：`KIT-COVERAGE-FLOOR` 已收口 ✅，原文与施工记录见归档「2026-11-13 收口」节）。2026-11-12 台账卫生批次：库存三单 `KIT-DEP-SECURITY-BUMP` / `KIT-SURFACE-FREEZE` / `KIT-REQUESTID-STDLIB` 已全部 ✅，原文与收口记录逐字移入归档「2026-11-12 收口（台账卫生批次）」节并补检索索引行。已收口单的正文与施工记录历史部分在归档文件里；新增工作一律另立单。

#### 2026-11-30 v2.0 门禁：本仓不新立单（附理由）

> 目标 §4 明写 `kit` **无 v2.0 目标增量**。本仓继续零业务概念、不加表结构、不因 v2.0 放宽依赖规则；门禁涉及的工具能力（沙箱、JWT、errors、decimal）只在消费方有真实需求时按痛点改，不预埋。

#### KIT-V2-W0-CAPABILITY · 服务令牌 capability 声明 [P0] ✅ 2026-12-01（`7c83567`）

> **2026-12-01 裁决（前提变更）**：上条「不新立单」针对的是**无消费方**的预埋。本单有真实消费方且已被设计点名：`tellurion-docs:docs/design/v2-0-implementation-design.md` §2.2 W0 的 `I-V02.P1` 明确要求「kit 增 capability claim + core `cmd/analysis` 校验」，且 core 已于 `9d99d6f` 落地消费面。按上条自己的「消费方有真实需求时才改」口径，本仓接单。

- **落点**：`auth/service_token.go`（`Capability` 闭集 + `IssueServiceTokenWithCapabilities` + `ParseServiceToken` 无声明即拒）、`auth/claims.go`、`auth/auth.go`；`CHANGELOG.md`、`docs/api-surface.txt`（`-update`，273 → 285 行）。
- **判据**：`go test ./auth -run TestServiceToken -v`（8 子用例：无声明/空声明/签发端越权/校验端越权/合法通过/线形状/白名单精确匹配/签名·过期·kind·禁用态不变）。
- **破坏性收紧（已知代价）**：`IssueServiceToken` 旧签名签出的令牌**不带声明、会被拒**；core 唯一调用点 `tools/issue_service_token.go` 已在同批改为必须显式给 `-capabilities`。CHANGELOG 已点名「谁被迫改代码」。
- **实测**：`go build/vet/test ./... -count=1` 全 0；总覆盖 86.6%（门 81%），`auth` 93.2%；守卫 `check_scope` / `check_release_matrix` / `check_surface_freeze` 全 0。
- **证据**：`reports/v2/E-V02-1/mutation-kit.log`（删「无声明即拒」分支 ⇒ exit 1，还原 SHA256 一致后 exit 0）。


## 二、跨仓指针（不在本仓，勿双写）

| 事项 | 去哪 |
|---|---|
| 契约形状与版本纪律 | `tellurion-contracts:docs/TASKS.md` |
| core 侧装配与鉴权消费 | `tellurion:docs/TASKS.md` |

## 维护本文件

- **新增单**：写全六字段；六字段里必须显式引用**冻结契约的路径与节号**（契约仓的包路径、设计文档的节号），不许写"参考相关实现"。
- **派工前先证伪前提**：读码核对工单写的前提；不符就停下回报 + 给拆法，不硬做、不扩范围。
- **跨仓引用写 `repo:path`**（如 `tellurion:docs/TASKS.md`），不做可点击相对链接。
- **顺序纪律**：同一波次内撞同一批文件的单按单号串行，一单一 commit。
