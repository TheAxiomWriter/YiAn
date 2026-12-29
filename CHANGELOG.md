# Changelog

## [0.2.1](https://github.com/TheAxiomWriter/YiAn/releases/tag/v0.2.1)

- JS 导航拒绝跨源跳转。新增 `--no-redirect` 和主文档跳转计数 `redirects`，用于配合 [YiAn-Skill v0.1.2](https://github.com/TheAxiomWriter/YiAn-Skill/releases/tag/v0.1.2) 的条件重试。
- 修正列表提取、长文本 UTF-8 截断提示、Markdown 链接与排版、二进制误读和部分中文乱码。只读文章与页脚组件分开判断，保留验证页、登录与限流保护。
- 改善 DOM 写入顺序、内联显隐、类名查询、节点深度限制及延迟按钮。支持同源 GET 的 Accept 和读取 Content-Type。
- 清理过期会话记录，拒绝不匹配的 Cookie 域。统一手动与自动表单的字段选择，支持在登录后接受含表单的页面，中断后恢复终端回显。
- 双栈直连可提前尝试另一地址族。按可见内存缩减并发，批量读取按空闲槽位补页并保序输出。增补回归测试和 Linux 竞态检测。

## [0.2.0](https://github.com/TheAxiomWriter/YiAn/releases/tag/v0.2.0) · 2026-12-25

首个公开版本，目标平台为 Linux x86_64。

- 支持 HTTP(S)、重定向、字符集处理、正文提取、CSS 选择与文本、Markdown、JSON、JSONL 输出。
- 默认静态读取。可按页启用 JavaScript、DOM 事件、定时器与同源数据读取。
- 支持独立命名会话、显式同源表单提交和终端人工接管。
- 继承带 Basic 认证的 HTTP(S) 系统代理。支持 `NO_PROXY`、`--require-proxy` 和脱敏配置检查。
- 提供 `muse`、`gemini`、`dot` 三档资源预设，每页独立回收，批次按输入顺序返回。
- 附带免编译便携包、校验值、测试工具和[测量结果](BENCHMARKS.md)。

**迁移提示**　使用早期试用版本的脚本需更新 `--profile`、`YIAN_PROFILE` 或命令文件名。不会自动迁移其他目录的 Cookie 或旧命令链接。
