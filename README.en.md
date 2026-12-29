![YiAn · 易安 — A text-first browser for AI agents](docs/banner.svg)

[![Release](https://img.shields.io/github/v/release/TheAxiomWriter/YiAn?label=release&color=176d61)](https://github.com/TheAxiomWriter/YiAn/releases/latest)
[![License: MIT](https://img.shields.io/badge/license-MIT-216a64)](LICENSE)
[![Platform](https://img.shields.io/badge/Linux-x86__64-293843)](https://github.com/TheAxiomWriter/YiAn/releases)
[![Go](https://img.shields.io/badge/Go-1.27.5-236482)](go.mod)

[简体中文](README.md)　·　**English**　·　[Agent Skill](https://github.com/TheAxiomWriter/YiAn-Skill)　·　[Linux download](https://github.com/TheAxiomWriter/YiAn/releases/download/v0.2.1/yian-linux-amd64.tar.gz)　·　[Release notes](CHANGELOG.md)

# YiAn

YiAn is a lightweight, text-first headless browser for AI agents such as **Muse, Gemini and Dot**. It reads a page into plain text, Markdown, JSON or JSON Lines. Static mode is the default. JavaScript is opt-in for trusted sites. Each page runs in a short-lived worker.

One Linux x86-64 executable. No Chrome installation, Node.js, Python runtime, GPU, model key or background service is required to read pages.

## Install without root

Run in an empty directory with access to system CA certificates, DNS and `/proc`. You can also download the bundle and checksum from [Releases](https://github.com/TheAxiomWriter/YiAn/releases/latest).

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

The restore script verifies the unpacked files and creates a local symlink. It does not change PATH or import browser data. The `yian` executable also runs independently. Keep the license notices with any redistribution.

## Read and verify

```sh
./yian --format json --links --select '.quote' --expect Einstein https://quotes.toscrape.com/
./yian --mode js --select '.quote .author' --expect Einstein https://quotes.toscrape.com/js/
printf '%s\n' https://example.com/ https://books.toscrape.com/ |
  ./yian --profile dot --batch - --format jsonl
```

Place options before URLs. With `--format json` a single URL returns an object, multiple URLs or a batch return an array. With `--format jsonl` each line is one result, in input order. Exit codes are 0 for success, 1 for a page failure and 2 for invalid usage or input. Check `ok`, `error` and `warnings` before consuming `text`. For an expected document, add `--expect` to make the result verifiable.

## Choose a resource profile

| Profile | Typical workload | Static / JS workers | Per-worker RSS threshold | Page budget |
| --- | --- | ---: | ---: | ---: |
| `muse` (default) | Memory-constrained hosts | 1 / 1 | 96 / 192 MiB | 2 MiB |
| `gemini` | Two CPU threads | 2 / 1 | 104 / 192 MiB | 3 MiB |
| `dot` | Higher throughput | 3 / 2 | 120 / 240 MiB | 4 MiB |

Choose with `--profile gemini`, `YIAN_PROFILE` or the executable name `yian-gemini`. Profiles are resource presets only. YiAn is independent and has no affiliation with the products named here. Sampled RSS thresholds can be exceeded briefly. Each CLI invocation manages its own workers. See [measurements and limitations](BENCHMARKS.md).

## Proxies and sessions

YiAn reads `HTTPS_PROXY`, `HTTP_PROXY` and `NO_PROXY` from its environment, with non-empty lowercase variants taking priority. HTTP and HTTPS proxies may include Basic credentials. Use URL encoding for reserved characters. Trust your proxy and protect the network hop that carries its credentials. Use `--require-proxy` when direct requests must be blocked. Check the redacted configuration before connecting.

```sh
./yian --config
./yian --require-proxy --format json https://example.com/
./yian --session docs-demo --interactive "$LOGIN_URL"
```

Set `LOGIN_URL` to an authorized HTTPS endpoint for the last command. A named session is restricted to one origin and stores plaintext cookies in a user-private directory. Use a controlling terminal for manual form entry and confirmation. Stop on verification challenges, denials and rate limits. YiAn cannot complete graphical challenges.

## Scope and development

YiAn implements navigation, extraction, scheduling, the DOM host, event processing and form handling. It uses Go's HTTP and TLS libraries, x/net/html, Cascadia and goja. It supports a subset of classic JavaScript, DOM events, timers and same-origin data loading. It has no layout engine, screenshots, ES module loader or full browser sandbox. Treat page content as untrusted data.

Build on Linux amd64 with Go 1.27.5 using `sh build.sh`. Run `sh scripts/check.sh` with Python 3.11+ and OpenSSL to test and package. See [Contributing](CONTRIBUTING.md), [Security](SECURITY.md), [Dependency inventory](DEPENDENCIES.md) and the [CLI guide in Chinese](CLI.md).

The original code is licensed under [MIT](LICENSE). [Third-party notices](THIRD_PARTY.txt) are included in each portable archive.
