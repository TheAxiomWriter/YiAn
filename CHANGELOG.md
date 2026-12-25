# Changelog

## [0.2.0](https://github.com/TheAxiomWriter/YiAn/releases/tag/v0.2.0) · 2026-12-25

首个公开版本，目标平台为 Linux x86_64。

- 支持 HTTP(S)、重定向、字符集处理、正文提取、CSS 选择与文本、Markdown、JSON、JSONL 输出。
- 默认静态读取。可按页启用 JavaScript、DOM 事件、定时器与同源数据读取。
- 支持独立命名会话、显式同源表单提交和终端人工接管。
- 继承带 Basic 认证的 HTTP(S) 系统代理。支持 `NO_PROXY`、`--require-proxy` 和脱敏配置检查。
- 提供 `muse`、`gemini`、`dot` 三档资源预设，每页独立回收，批次按输入顺序返回。
- 附带免编译便携包、校验值、测试工具和[测量结果](BENCHMARKS.md)。

**迁移提示**　使用早期试用版本的脚本需更新 `--profile`、`YIAN_PROFILE` 或命令文件名。不会自动迁移其他目录的 Cookie 或旧命令链接。
