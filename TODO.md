# LazyOption TODO

## 行情数据与 OPRA 架构

- [ ] **独立配置行情源与交易 Broker**: 在设置和扫描器中允许独立配置并混用行情数据提供方与交易 broker，而不是两者都从同一套 `selectBroker` 凭证解析。
- [ ] **可选的 OPRA 实时行情源**: 支持将行情数据源切换至专用 OPRA 实时源（如 Polygon/Massive、MarketData.app、Databento 或 IBKR/Futu/Longbridge），同时保持 LazyOption 本地确定性 Black-Scholes Greek 计算为默认方案。
- [ ] **模拟盘盘口深度与部分成交约束**: 在 `internal/broker/sim` 中可选启用基于 `BidSize`/`AskSize` 的盘口深度和部分成交约束。

## 0DTE 与日内执行

- [ ] **宏观事件禁入 (`schedule.blackout_events`)**: 已在 `Universe & Schedule` 下实现全天持仓期事件禁入（`ScheduleSpec.BlackoutEvents`，当所选事件日期与 `[entryDate, latestLegExpDate]` 在 `America/New_York` 时区存在重叠时禁止入场；未同步或超出覆盖范围时默认拒绝并为安全起见拒绝入场，通过 `StrategyEvalDiagnostics` 暴露拦截原因），并实现了官方美联储 FOMC 日历的手动同步（`POST /api/settings/events/sync`，MCP `event_calendar_sync`，持久化在 `data/market/calendar/fomc.json`）；**待办**：CPI/NFP/PCE/PPI 日程、基于规则的 `Quad Witching` / 月度 `OpEx`、SQLite 自定义禁入日期，以及可选的定期 FRED API（`fred/release/dates`）同步。

## 持久化与数据库

- [ ] **SQLite 数据库模式迁移**: 待 v1 模式稳定或现有数据库需要无损升级时，新增 `schema_migrations(version, name, applied_at)` 记录表，将当前模式冻结为 `001_initial_schema`（并对既有数据库做基线识别），启动时按顺序执行嵌入式编号 SQL 迁移，并更新 `AGENTS.md` 以替换"干净 v1 模式"规则。
