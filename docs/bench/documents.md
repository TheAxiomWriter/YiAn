# Reading a reference manual · source preview

## One question, two paths

[The test](../../tests/reading.py) generates a 30-method reference on loopback. Find Method 21's return code, retry interval and last parameter's accepted range. A full read and a guarded section read both returned code 421, 42 seconds and 252–352 bytes. The section excluded Method 22. Changing the code on the server between requests caused extraction to fail without returning stale text. A missing heading in a JSONL batch did not prevent the next item from succeeding.

| Path | Requests | JSON characters | Peak worker KiB | Sum of CLI wall times |
| --- | ---: | ---: | ---: | ---: |
| Full | 1 | 31,024 | 12,324 | 7.424 ms |
| Outline | 1 | 1,616 | 12,196 | 6.711 ms |
| Section 21 | 1 | 1,336 | 12,068 | 6.608 ms |
| Outline then section | 2 | 2,952 | 12,196 | 13.319 ms |

[Single observation](reading.json). The two-step path saves context here and takes longer. It downloads and parses the page twice. A short page or a task requiring most sections may favor a single read. The digest covers the filtered DOM and URL context. It is for detecting drift, not authenticating sources.

A [separate capture](token-counts.json) counted full JSON stdout, including newlines, with **js-tiktoken 1.0.21** and **o200k_base**. The full read took 8,006 tokens, the outline 560 and the section 391. This counts only the serialized results, without prompt, tool framing or model response. The second capture had 31,024 / 1,617 / 1,337 characters. Ephemeral ports, digests, memory and timing fields can vary. No account or model call was used.

## Cost of the optional features

The [baseline](README.md) is the host-policy change at `948dd599b8ff2c10663e8a1e64908553e3548ca4`. Its executable is 17,051,772 bytes. A local [outline-only prototype](outline-prototype.json) added 20,480 bytes. The final [document build](documents.json) includes opt-in document Markdown and script presence hints and adds another 12,288 bytes, for 17,084,540 bytes total. The prototype is an intermediate measurement without a release or standalone source tag. The final archive is 6,600,596 bytes locally.

| Build | Case | First ms | p50 ms | p95 ms | Tree MiB | Worker MiB | Chars |
| --- | --- | ---: | ---: | ---: | ---: | ---: | ---: |
| Policy | static-1 | 9.888 | 8.985 | 11.236 | 22.28 | 11.32 | 265 |
| Policy | js-1 | 13.769 | 13.126 | 14.866 | 25.27 | 14.44 | 253 |
| Policy | static-20 | 129.279 | 95.837 | 131.874 | 22.81 | 11.32 | 5321 |
| Policy | js-20 | 128.694 | 148.176 | 174.939 | 25.92 | 14.44 | 5081 |
| Prototype | static-1 | 8.527 | 7.799 | 9.757 | 22.43 | 11.40 | 265 |
| Prototype | js-1 | 10.728 | 10.987 | 11.439 | 25.41 | 14.52 | 253 |
| Prototype | static-20 | 88.273 | 97.736 | 143.187 | 23.20 | 11.52 | 5322 |
| Prototype | js-20 | 157.828 | 167.502 | 207.104 | 26.30 | 14.52 | 5093 |
| Documents | static-1 | 17.061 | 11.55 | 14.275 | 22.55 | 11.54 | 266 |
| Documents | js-1 | 12.868 | 12.479 | 17.573 | 25.52 | 14.53 | 254 |
| Documents | static-20 | 103.943 | 110.593 | 127.713 | 23.28 | 11.54 | 5321 |
| Documents | js-20 | 171.828 | 144.889 | 210.392 | 26.30 | 14.54 | 5088 |

The table uses the [first-stage method](README.md) with the same cgroup limits and fixtures. It measures ordinary reads, with no document options. Latency varied across short sequential runs. [Recovery checks](doc-checks.json) passed 68/68 and [proxy checks](doc-proxy.json) passed 42/42 on the complete build. The outline-only intermediate build was not separately run through the full packaging suite.

### Reversing the order

The document build's single static read was slower in the first series. As a cross-check, run the same [measurement script](../../tests/measure.py) with `--repeat 5` in this order on the same constrained host, using the three verified executables. Use stable, policy, documents, documents, policy, stable. Drop the first trial per block and pool the remaining ten per build. Here are [all six blocks](crossover.json) and their pooled nearest-rank p50 times in ms.

| Build | Static | JS | Static × 20 | JS × 20 |
| --- | ---: | ---: | ---: | ---: |
| stable | 9.022 | 11.972 | 103.219 | 149.891 |
| policy | 10.586 | 12.294 | 98.638 | 150.326 |
| documents | 11.02 | 12.451 | 108.915 | 166.58 |

These small runs do not establish performance parity. Check real documents on the target hosts before drawing a conclusion.

## Replay from source

Build with `sh build.sh`. Use the same limits as in [the baseline](README.md). Use a new directory for the optional raw capture.

```sh
python3 -I -B tests/reading.py --bin ./yian --out reading.json --capture capture
python3 -I -B tests/measure.py --bin ./yian --repeat 10 --out documents.json
```

For optional token counting, use a separate test environment with `js-tiktoken@1.0.21` installed. Node and the tokenizer are not needed by YiAn or the regular test suite.

```js
const fs = require('node:fs')
const encoder = require('js-tiktoken').getEncoding('o200k_base')
for (const name of ['full', 'outline', 'section']) {
  const raw = fs.readFileSync('capture/' + name + '.json', 'utf8')
  console.log(name, [...raw].length, encoder.encode(raw).length)
}
```

The [Markdown tests](../../format_docs_test.go) cover language labels, escapes, definition pairs, ordinary format compatibility, fallback on complex structures and marker-only hints. The added format requires `--format doc-md`. Marker detection never follows embedded URLs or interprets the script body.
