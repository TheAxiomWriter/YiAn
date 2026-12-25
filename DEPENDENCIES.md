# 易安 YiAn 0.2.0 依赖和许可证

程序以 Go 1.27.5、CGO_ENABLED=0、GOAMD64=v1 构建。成品内置下列通用组件。执行时不加载 Python、Node、JVM、系统浏览器或额外共享库。Linux 需要 /proc、网络解析、可执行文件权限和操作系统的 HTTPS 根证书。默认不启动任何监听服务。

| 来源 | 版本 | 用途 | 许可证 |
| --- | --- | --- | --- |
| [Go](https://go.dev/) | 1.27.5 | 运行时、HTTP、TLS、Cookie、进程和文件操作 | BSD-3-Clause |
| [goja](https://github.com/dop251/goja) | v0.0.0-20261224144934-61795315d335 | ECMAScript 虚拟机 | MIT，含 Lucent 和 V8 数字转换代码声明 |
| [Cascadia](https://github.com/andybalholm/cascadia) | v1.3.5 | CSS 选择器 | BSD-2-Clause |
| [x/net](https://pkg.go.dev/golang.org/x/net) | v0.65.0 | HTML5、字符集识别、公共后缀、IDNA 和环境代理匹配 | BSD-3-Clause |
| [x/sys](https://pkg.go.dev/golang.org/x/sys) | v0.51.0 | Linux 文件锁与资源限制 | BSD-3-Clause |
| [x/term](https://pkg.go.dev/golang.org/x/term) | v0.49.0 | 终端无回显输入 | BSD-3-Clause |
| [x/text](https://pkg.go.dev/golang.org/x/text) | v0.45.0 | 字符集转换，间接 | BSD-3-Clause |
| [regexp2/v2](https://github.com/dlclark/regexp2) | v2.11.0 | JS 正则表达式，间接 | MIT |
| [sourcemap](https://github.com/go-sourcemap/sourcemap) | v2.1.3+incompatible | goja 间接依赖，关闭脚本源码映射加载 | BSD-2-Clause |
| [pprof](https://github.com/google/pprof) | v0.0.0-20230207041349-798e818bf904 | goja 间接依赖，无诊断端口 | Apache-2.0 |

go.sum 还记录上游测试使用的 Masterminds/semver/v3 v3.5.0 和 goccy/go-yaml v1.19.2，均为 MIT，未链接进发布程序。THIRD_PARTY.txt 附上第三方许可证、补充声明和 Go 专利授权文本。

易安原创代码按 [MIT](LICENSE) 许可发布。第三方代码保留各自许可。测试脚本使用系统 Python 3.11+ 标准库，若有 OpenSSL 命令会额外检验证书信任与拒绝，测试阶段不安装软件。便携包用系统 tar、gzip、sh 和 coreutils 解压、校验及建链接。
