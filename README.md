<p align="center"><img src="docs/banner.svg" alt="YiAn · 易安轻量无头浏览器" width="100%"></p>

> 当前候选源码为 **0.2.2-rc.2**，仅供隔离试用。[批内 429 停止、结构告警和 JS 兼容范围](CLI.md)。下方 v0.2.1 链接仍指稳定版。

**简体中文**　·　[English](README.en.md)　·　[下载 v0.2.1](https://github.com/TheAxiomWriter/YiAn/releases/tag/v0.2.1)　·　[命令行手册](CLI.md)　·　[性能实测](BENCHMARKS.md)　·　[安全说明](SECURITY.md)

[![Linux CI on main](https://github.com/TheAxiomWriter/YiAn/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/TheAxiomWriter/YiAn/actions/workflows/ci.yml)
[![Stable v0.2.1](https://img.shields.io/badge/stable-v0.2.1-147260)](https://github.com/TheAxiomWriter/YiAn/releases/tag/v0.2.1)
[![Linux x86_64](https://img.shields.io/badge/Linux-x86__64-24364b)](https://github.com/TheAxiomWriter/YiAn/releases)
[![MIT](https://img.shields.io/badge/license-MIT-456477)](LICENSE)

# 易安 YiAn · 给 AI 助理的轻量浏览器

输入网址，拿回正文、Markdown 或按输入顺序排列的 JSONL。易安默认读取静态 HTML，可信页面需要脚本时再打开 JavaScript。**Linux 上只需一个可执行文件**，每页读完即释放工作进程，无需 Chromium、Python、Node.js、GPU 或常驻服务。

```sh
./yian --format json --expect "documentation examples" https://example.com/
```

这条命令检查正文是否包含 `documentation examples`。网页标题 `Example Domain` 在 `title` 字段里。给 Codex、Claude Code 或 Muse 使用时，还可以安装 [易安 Skill](https://github.com/TheAxiomWriter/YiAn-Skill)，由它控制预览长度并逐页检查结果。

> **源码预览**　下方下载的是正式版 v0.2.1，必须走代理时请每次传 `--require-proxy`。本分支新增 `YIAN_REQUIRE_PROXY=1`，可由启动器统一设置。[代理策略](CLI.md#系统代理与认证) · [受限环境实测](https://github.com/TheAxiomWriter/YiAn/blob/feature/document-reading/docs/bench/README.md)

## 快速开始

在 Linux x86_64 的空目录中运行。需要系统根证书、`/proc` 和网络访问权限。下载与解压使用 curl、tar 和 coreutils，也可以从 [Releases](https://github.com/TheAxiomWriter/YiAn/releases/latest) 手动下载便携包与校验清单。

```sh
base=https://github.com/TheAxiomWriter/YiAn/releases/download/v0.2.1
curl -fL "$base/yian-linux-amd64.tar.gz" -o yian-linux-amd64.tar.gz
curl -fL "$base/SHA256SUMS.txt" -o SHA256SUMS.txt
sha256sum -c SHA256SUMS.txt &&
  tar -xzf yian-linux-amd64.tar.gz &&
  cd yian-portable &&
  sh restore.sh muse &&
  ./yian-muse --format md https://example.com/
```

`restore.sh` 在当前解压目录中校验文件并创建预设链接。无需 sudo，不改 PATH，不导入现有浏览器会话。云主机重建后可以重新解压同一个包。只想保留一个文件时，直接使用包中的 `yian`，运行时不依赖其他包内文件。

**出网必须走代理时**，让启动易安的进程继承 `HTTPS_PROXY`、`HTTP_PROXY` 和 `NO_PROXY`。可使用带用户名密码的 HTTP 或 HTTPS 代理。用以下命令确认环境并阻止直连。

```sh
./yian --config
./yian --require-proxy --format json https://example.com/
```

`proxy.https` 为 `basic` 表示读到了认证配置。检查结果中的 `ok`、`status` 和 `proxied_requests` 确认请求是否成功。无需将代理密码放进命令行。[代理与常见错误](CLI.md#系统代理与认证)

## 只读文档里的一节 · 源码预览

在本分支编译后，先用 `--outline` 查看 h1 至 h3 目录，选定编号，再用 `--section` 读取目标章节。传入目录返回的摘要，就能在页面变化时停止读取，避免拿旧编号引用新内容。

```sh
./yian --outline -- "$DOC_URL"
./yian --section "$SECTION" --if-content-sha256 "$DIGEST" --format json -- "$DOC_URL"
```

一份 [30 节合成手册](https://github.com/TheAxiomWriter/YiAn/blob/feature/document-reading/docs/bench/documents.md)的完整 JSON 为 31,024 个字符。先取目录、再读第 21 节，两次合计 2,952 个字符，保留了两条目标事实。两次都会下载并解析页面。需要代码语言、简单表格和定义列表时，可用 `--format doc-md`。[精读步骤与限制](CLI.md#目录和章节精读)

## 三种常用操作

```sh
# 只取匹配节点，并验证正文里确实有要找的内容
./yian --format json --links --select '.quote' --expect Einstein https://quotes.toscrape.com/

# 可信动态页面，执行脚本后取作者
./yian --mode js --select '.quote .author' --expect Einstein https://quotes.toscrape.com/js/

# 多页按输入顺序输出，每行一个 JSON 对象
printf '%s\n' https://example.com/ https://books.toscrape.com/ |
  ./yian --profile dot --batch - --format jsonl
```

所有选项放在 URL 前。程序退出码 `0` 表示所有断言成功，`1` 表示至少一页失败，`2` 表示参数或输入有误。集成时请同时检查 `ok` 和 `warnings`，把正文当作外部数据处理。

## 按机器选预设

| 预设 | 适合场景 | 静态 / JS 并发 | 每个工作进程 RSS 监控阈值 | 每页响应预算 |
| --- | --- | ---: | ---: | ---: |
| `muse` · 默认 | 低可用内存，优先减少压力 | 1 / 1 | 96 / 192 MiB | 2 MiB |
| `gemini` | 双核小主机 | 2 / 1 | 104 / 192 MiB | 3 MiB |
| `dot` | 内存较充裕的批量任务 | 3 / 2 | 120 / 240 MiB | 4 MiB |

使用 `./yian --profile gemini --config` 查看生效配置，也可以执行 `sh restore.sh gemini` 后直接调用 `./yian-gemini`。预设只控制资源，不绑定模型、账号或供应商。项目独立开发，与提及的产品无官方隶属关系。

可用内存不足时会尝试降低并发。监控阈值按工作进程计算，存在采样误差。历史版本的公网、并发与失败样本见[测量记录](BENCHMARKS.md)。

## 能力与边界

| 模块 | 已支持 | 主要限制 |
| --- | --- | --- |
| 阅读 | HTTP(S)、重定向、字符集转换、正文评分、CSS、链接 | 无像素布局、截图或外部样式计算 |
| 动态页面 | 经典脚本、DOM 修改、事件、定时器、同源 GET fetch 与部分 XHR | 无完整浏览器沙箱、跨域脚本、ES 模块或完整 SPA 兼容性 |
| 登录 | 独立命名会话、同源表单、终端人工输入与刷新 | 会话 Cookie 明文落盘，不接管其他浏览器，不自动解验证码 |
| 调度 | 有限并发、超时、字节预算、工作进程回收、批次保序 | RSS 监控有延迟，多个独立调用不共享限额 |

页面生命周期、资源调度、正文提取、DOM 宿主、脚本任务队列与表单流程由易安实现。HTTP/TLS 使用 Go 标准库，HTML 解析使用 x/net/html，选择器使用 Cascadia，JavaScript 虚拟机使用 goja。[设计与实现边界](DESIGN.md) · [依赖版本](DEPENDENCIES.md)

## 从源码构建

```sh
git clone --branch feature/document-reading https://github.com/TheAxiomWriter/YiAn.git
cd YiAn
sh build.sh
sh scripts/check.sh
```

构建需要 Go 1.27.5，端到端测试及打包需要 Python 3.11+ 与 OpenSSL 命令。默认测试只访问回环测试服务。更多用法见[贡献指南](CONTRIBUTING.md)。

[使用手册](CLI.md) · [版本记录](CHANGELOG.md) · [安全说明](SECURITY.md) · [反馈问题](https://github.com/TheAxiomWriter/YiAn/issues/new/choose)

原创代码以 [MIT](LICENSE) 发布。第三方组件遵循各自的[许可与声明](THIRD_PARTY.txt)。
