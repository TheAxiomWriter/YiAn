# Host policy · constrained Linux run

For the subsequent reading prototype, see [document extraction and controlled comparisons](documents.md).

Compare [v0.2.1](v0.2.1.json) at `1755528c79057d69393d0e5eb24020eee13a2b00` with [the host-policy build](policy.json) at `948dd599b8ff2c10663e8a1e64908553e3548ca4`. The files include executable SHA-256 identifiers and all 88 launch samples. Both executables were 17,051,772 bytes. A local rebuild of the full portable archive changed from 6,581,131 to 6,582,665 bytes, including the updated guides and artwork.

| Build | Case | First ms | p50 ms | p95 ms | Tree MiB | Worker MiB | Chars |
| --- | --- | ---: | ---: | ---: | ---: | ---: | ---: |
| v0.2.1 | static-1 | 11.097 | 8.449 | 9.395 | 22.24 | 11.32 | 265 |
| v0.2.1 | js-1 | 13.09 | 10.856 | 12.182 | 25.32 | 14.44 | 253 |
| v0.2.1 | static-20 | 91.513 | 97.891 | 158.583 | 22.84 | 11.38 | 5323 |
| v0.2.1 | js-20 | 125.028 | 143.374 | 192.415 | 25.94 | 14.44 | 5083 |
| Policy | static-1 | 9.888 | 8.985 | 11.236 | 22.28 | 11.32 | 265 |
| Policy | js-1 | 13.769 | 13.126 | 14.866 | 25.27 | 14.44 | 253 |
| Policy | static-20 | 129.279 | 95.837 | 131.874 | 22.81 | 11.32 | 5321 |
| Policy | js-20 | 128.694 | 148.176 | 174.939 | 25.92 | 14.44 | 5081 |

In WSL2 Ubuntu 24.04 x86_64, the entire fixture ran in one user cgroup with two logical CPUs (affinity 0–1), a 200% quota, a 1,800 MiB limit and zero group swap. Parent limits can be lower. This is a simulation. It measures neither a cloud VM nor public network latency.

Each case starts a fresh process 11 times. The first launch is separate, with OS caches left intact. Warm p50 and p95 use nearest rank on the next 10 launches. Here p95 is the slowest of those 10. Times include startup and sampling. Maxima cover all 11 trials. Chars count Unicode code points in the entire serialized stdout, including whitespace. No model tokenizer was used. Runs were sequential and short. Differences include scheduling and cache effects. Do not infer a speedup or a latency guarantee.

The CLI used the muse preset with one worker at a time. The cases read a static article or an inline JS fixture, once or 20 times serially per process. All content and script-count assertions passed. Tree is the largest sampled sum of CLI and child VmRSS. Sampling sleeps 1 ms per loop and excludes the harness. A short peak can be missed and shared pages counted twice. Worker is the largest per-worker getrusage peak.

The local timing cases use loopback with host policy unset. [Separate proxy checks](proxy.json) use temporary credentials and certificates and include mandatory policy, redirects, scripts, fetch, forms, authentication failure and direct fallback refusal (42/42). The [short integration run](checks.json) passed 68/68 including timeout and forced-worker recovery. Five of ten documents deliberately need JS. Static mode found the target on five and JS mode on all ten. The host memory fields in this file describe the VM. The cgroup values in the timing files govern the test processes.

## Replay

To reproduce the policy build, run from the host-policy commit above on a Linux filesystem with user systemd, delegated cgroup v2 controllers and CPU IDs 0 and 1. Use an isolated test environment with permission for loopback. The runtime does not need systemd. Verify the original executable against the v0.2.1 release first.

```sh
sh build.sh
run_limited() {
  systemd-run --user --scope -q -p MemoryMax=1800M -p MemorySwapMax=0 -p CPUQuota=200% taskset -c 0,1 "$@"
}
run_limited python3 -I -B tests/measure.py --bin "$STABLE_YIAN" --repeat 10 --out stable.json
run_limited python3 -I -B tests/measure.py --bin ./yian --repeat 10 --out candidate.json
run_limited python3 -I -B tests/bench.py --profile muse --repeat 1 --out checks.json
run_limited python3 -I -B tests/proxy.py --out proxy.json
```

Set `STABLE_YIAN` to the absolute path of the verified baseline. Check the visible limits in the reports. Machines without delegated controllers should report their actual limits separately. `sh scripts/check.sh` runs the full offline suite, including all three profiles and package restoration.
