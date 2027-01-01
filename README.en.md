<p align="center"><img src="docs/banner.svg" alt="YiAn · 易安轻量无头浏览器" width="100%"></p>

> **0.2.2-rc.2** is an isolated preview. The v0.2.1 download below remains stable. See CLI.md for the per-batch 429 stop policy and structured warnings.

[简体中文](README.md)　·　**English**　·　[Download v0.2.1](https://github.com/TheAxiomWriter/YiAn/releases/tag/v0.2.1)　·　[CLI guide · 中文](CLI.md)　·　[Measurements](BENCHMARKS.md)　·　[Security](SECURITY.md)

[![Linux CI on main](https://github.com/TheAxiomWriter/YiAn/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/TheAxiomWriter/YiAn/actions/workflows/ci.yml)
[![Stable v0.2.1](https://img.shields.io/badge/stable-v0.2.1-147260)](https://github.com/TheAxiomWriter/YiAn/releases/tag/v0.2.1)
[![Linux x86_64](https://img.shields.io/badge/Linux-x86__64-24364b)](https://github.com/TheAxiomWriter/YiAn/releases)
[![MIT](https://img.shields.io/badge/license-MIT-456477)](LICENSE)

# YiAn · Text-first browsing for AI agents

Turn a URL into clean text, Markdown or ordered JSONL. One Linux executable reads static HTML by default and runs JavaScript only when requested for a trusted page. Each worker exits after one page. No Chromium, Python, Node.js, GPU or background service required.

```sh
./yian --format json --expect "documentation examples" https://example.com/
```

**Calling from an agent?** [YiAn Skill](https://github.com/TheAxiomWriter/YiAn-Skill) adds bounded previews, an offline doctor and installation paths for clients including Codex, Claude Code and Muse.

> **Source preview** · The stable download below is v0.2.1. It needs `--require-proxy` on every invocation. In this branch a launcher can set `YIAN_REQUIRE_PROXY=1` for all child invocations. See [the proxy policy](CLI.md#系统代理与认证) and [controlled measurements](https://github.com/TheAxiomWriter/YiAn/blob/feature/document-reading/docs/bench/README.md).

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

## Read one section · source preview

Build this branch to try `--outline` and `--section N`. Select a numbered heading from the outline, then pass its document's `content_sha256` with `--if-content-sha256` to reject a changed scope. Both operations fetch and parse the page. Keep the URL, mode and any CSS scope identical. An optional `--select` must match exactly one eligible node.

```sh
./yian --outline -- "$DOC_URL"
./yian --section "$SECTION" --if-content-sha256 "$DIGEST" --format json -- "$DOC_URL"
```

The outline lists up to 100 nonempty h1–h3 headings in DOM order, each limited to 240 UTF-8 bytes. A section includes nested headings and stops at the next heading of equal or higher rank. The digest covers the scoped, filtered DOM and URL context. An outline may flag inline JSON-LD or Next.js markers without reading the payload. Use `--format doc-md` for language labels, simple tables and definition pairs. Plain `md` keeps its previous behavior.

In [one 30-section fixture](https://github.com/TheAxiomWriter/YiAn/blob/feature/document-reading/docs/bench/documents.md), full JSON took 31,024 characters. The outline and selected section together took 2,952 characters and retained both target facts. This took two requests.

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

**Source preview only.** Set `YIAN_REQUIRE_PROXY=1` in the trusted launcher. Unset, empty and `0` preserve existing behavior. Other values fail before navigation. A required proxy rules out `--local` and direct fallback, even on a `NO_PROXY` match. A trusted proxy must enforce its own destination rules after DNS resolution. This environment setting only applies to processes that inherit it. Hosts that must enforce egress across programs need network controls.

YiAn reads `HTTPS_PROXY`, `HTTP_PROXY` and `NO_PROXY` from its environment, with non-empty lowercase variants taking priority. HTTP and HTTPS proxies may include Basic credentials. Use URL encoding for reserved characters. Trust your proxy and protect the network hop that carries its credentials. Use `--require-proxy` when direct requests must be blocked. Check the redacted configuration before connecting.

```sh
./yian --config
./yian --require-proxy --format json https://example.com/
./yian --session docs-demo --interactive "$LOGIN_URL"
```

Set `LOGIN_URL` to an authorized HTTPS endpoint for the last command. A named session is restricted to one origin and stores plaintext cookies in a user-private directory. Use a controlling terminal for manual form entry and confirmation. Stop on verification challenges, denials and rate limits. YiAn cannot complete graphical challenges.

## Scope and development

YiAn implements navigation, extraction, scheduling, the DOM host, event processing and form handling. It uses Go's HTTP and TLS libraries, x/net/html, Cascadia and goja. It supports a subset of classic JavaScript, DOM events, timers and same-origin data loading. It has no layout engine, screenshots, ES module loader or full browser sandbox. Treat page content as untrusted data.

Build the checked-out branch on Linux amd64 with Go 1.27.5 using `sh build.sh`. Run `sh scripts/check.sh` with Python 3.11+ and OpenSSL to test and package. See [Contributing](CONTRIBUTING.md), [Security](SECURITY.md), [Dependency inventory](DEPENDENCIES.md) and the [CLI guide in Chinese](CLI.md).

The original code is licensed under [MIT](LICENSE). [Third-party notices](THIRD_PARTY.txt) are included in each portable archive.
