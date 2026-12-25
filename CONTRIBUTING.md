# Contributing to YiAn

欢迎提交可复现的问题、解析用例、性能对照和文档修复。中文或英文均可。Security reports belong in a private channel. See [SECURITY.md](SECURITY.md).

## Local checks

在 Linux x86_64 上准备 Go 1.27.5、Python 3.11+、OpenSSL 命令及常用 shell 工具。首次构建需要下载 Go 模块。测试服务器只监听回环地址，测试凭据和证书临时创建。

```sh
git clone https://github.com/TheAxiomWriter/YiAn.git
cd YiAn
gofmt -l .
sh build.sh
sh scripts/check.sh
```

- `build.sh` 校验依赖、运行 vet 和 Go 测试，然后生成 `./yian`。
- `scripts/check.sh` 运行三档端到端测试、代理测试和打包恢复测试，将报告写入 `dist/`。
- `python3 -B scripts/package.py` 仅重新打包已构建的程序和白名单内的文件。源码树根目录的 `restore.sh` 随便携包运行，依赖包内校验清单。
- `tests/public.py` 会访问公开网站，不属于默认 CI。先确认网络和目标站点允许访问。

## Before sending a pull request

1. Describe the user-visible problem and the smallest input that reproduces it. Use synthetic HTML and local servers in tests.
2. Keep the static path free of JavaScript initialization. Check output ordering, exit status and limits when changing the scheduler.
3. Never commit real URLs with sensitive query parameters, session files, proxy credentials or raw user logs.
4. For new dependencies, explain why they are needed and update [the inventory](DEPENDENCIES.md) and [license notices](THIRD_PARTY.txt).
5. Include the commands you ran and any untested cases. If performance is affected, give the input, machine constraints and measurement method.

The original project code is released under [MIT](LICENSE). Please ensure you have permission to contribute any material you submit.
