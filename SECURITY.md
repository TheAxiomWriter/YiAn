# Security · 安全说明

## Report an issue privately

Please use **Security → Report a vulnerability** on this repository if the option is available. Otherwise, open a public issue asking for a private contact channel **without technical details**. Never attach live cookies, proxy settings, passwords, private URLs, tokens, site captures or complete environment dumps. Include the affected release, impact and a minimal synthetic reproduction in the private report. The current release is the maintenance target.

如发现安全问题，优先通过仓库的私密漏洞报告入口联系维护者。若入口不可用，可在 Issue 中仅请求私密联系方式，切勿公开细节或凭据。请用合成数据复现，并说明版本、影响和触发条件。

## 使用边界

- **默认静态读取。** JS 模式用于可信网页。独立进程负责回收内存与超时控制，未实现完整浏览器沙箱、站点隔离及全部 CSP 语义。处理不可信输入时请另外限制账号权限、网络和可用内存。
- **跳转与策略。** v0.2.1 起，JS 模式拒绝跨源跳转。对需要固定地址的重试使用 `--no-redirect`。仅含 frame-ancestors、img-src、font-src、media-src 的策略不会阻断独立文本页。其余 CSP 指令仍保守阻止脚本与表单。不要为兼容性删除站点策略。
- **限制出站访问。** 默认直连过滤受限地址。`--local` 只供回环测试。经代理时目标域名由代理解析，可信代理须在解析后执行出站策略。需要强制代理时使用 `--require-proxy`。不要允许网页决定代理、会话、命令行参数或目标网络。
- **凭据仅留在本地。** 代理地址通过进程环境继承。明文 HTTP 代理这一跳可能暴露 Basic 凭据，请在可信网络中使用并优先选择 HTTPS 代理。不要把环境变量值放入脚本、日志、截图或 Issue。
- **命名会话会落盘。** Cookie 保存在用户私有目录中，明文文件权限为 0600。不同信任域请使用不同的操作系统账号。同一用户运行的多个进程仍可能读到文件。表单凭据建议使用终端交互或 stdin。不要提交会话目录。
- **把输出当成外部数据。** 正文、链接、警告、最终 URL 和 Markdown 可能含敏感信息或诱导指令。先检查 `ok` 和 `warnings`，再选择哪些字段交给 Agent。对用作参数的网址先校验协议，并用 `--` 结束选项解析。
- **尊重站点限制。** 收到 `manual_required`、`access_denied` 或 `rate_limited` 后停止自动操作。人工接管仅限终端输入和刷新。禁止自动破解验证或借用其他浏览器会话。

## Operational limits

Use static mode by default. Only enable JavaScript for trusted pages. Use a dedicated OS identity for each trust boundary, an egress policy at your proxy and external resource limits where required. A page worker provides cleanup and crash recovery. It cannot replace an OS sandbox. Treat all content as untrusted data, including extracted links and form descriptions.
