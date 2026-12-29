![YiAn · 易安 — A text-first browser for AI agents](docs/banner.svg)

[![Release](https://img.shields.io/github/v/release/TheAxiomWriter/YiAn?label=release&color=176d61)](https://github.com/TheAxiomWriter/YiAn/releases/latest)
[![License: MIT](https://img.shields.io/badge/license-MIT-216a64)](LICENSE)
[![Platform](https://img.shields.io/badge/Linux-x86__64-293843)](https://github.com/TheAxiomWriter/YiAn/releases)
[![Go](https://img.shields.io/badge/Go-1.27.5-236482)](go.mod)

**简体中文**　·　[English](README.en.md)　·　[Agent Skill](https://github.com/TheAxiomWriter/YiAn-Skill)　·　[下载 Linux 版](https://github.com/TheAxiomWriter/YiAn/releases/download/v0.2.1/yian-linux-amd64.tar.gz)　·　[命令行手册](CLI.md)　·　[实测报告](BENCHMARKS.md)

# 易安 YiAn

专为 **Muse、Gemini、Dot 等 AI Agent** 设计的轻量无头浏览器。把网页读成正文、Markdown 或结构化 JSON，方便助理检索资料、跟踪页面和处理简单表单。

默认只解析网页和提取正文。需要动态内容时，可以单独为可信页面打开 JavaScript。每页由独立进程处理，结束就释放。**无需安装 Chrome、Node.js 或 Python，不开常驻端口，不依赖 GPU。**

```sh
./yian --format md https://example.com/
```

> ### Example Domain
>
> This domain is for use in documentation examples without needing permission. Avoid use in operations.
>
> [Learn more](https://iana.org/domains/example)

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

可用内存不足时会尝试降低并发。监控阈值按工作进程计算，存在采样误差。一次 Ubuntu 24.04 WSL2 测试中，`muse` 读取本地短文的进程组采样峰值为 **23.1 MiB**，启动到输出的中位数为 **12.12 ms**。公网、并发、失败样本与测量方法见[完整报告](BENCHMARKS.md)。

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
git clone https://github.com/TheAxiomWriter/YiAn.git
cd YiAn
sh build.sh
sh scripts/check.sh
```

构建需要 Go 1.27.5，端到端测试及打包需要 Python 3.11+ 与 OpenSSL 命令。默认测试只访问回环测试服务。更多用法见[贡献指南](CONTRIBUTING.md)。

[使用手册](CLI.md) · [版本记录](CHANGELOG.md) · [安全说明](SECURITY.md) · [反馈问题](https://github.com/TheAxiomWriter/YiAn/issues/new/choose)

原创代码以 [MIT](LICENSE) 发布。第三方组件遵循各自的[许可与声明](THIRD_PARTY.txt)。
