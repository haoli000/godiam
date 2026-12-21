# Testing godiam

Run these commands from the **repository root**. The suite-specific guides
use their own directories unless they show an explicit `cd`.

## Choose a check

```sh
make unit-test                                      # Go tests with the race detector
go test -race -count=1 -coverprofile=coverage.out ./...
go tool cover -func=coverage.out | tail -1           # Statement coverage
go test -run '^$' -bench . -benchmem ./pkg/...      # Go microbenchmarks
make -C tests/dra build test                        # One Docker suite
```

`make check` also formats files, runs `go mod tidy`, vets and lints the code.
At the repository root, `make test` only builds the Docker image and generates
an example configuration. Inside a suite, `make test` runs the previously
built image. **Rebuild after changing code or fixtures.**

## Docker suites

Use a Linux container runtime. On macOS, `docker info` should show a running
server before you start. The freeDiameter image requires linux/amd64 or
emulation. The endurance suite adds `NET_ADMIN` inside its container to
simulate a network partition.

| Suite | What to check |
| --- | --- |
| [dra](dra/README.md) | A request crosses two godiam relays and the answer returns to the client. |
| [dra_integration](dra_integration/README.md) | godiam and freeDiameter route through a mixed relay chain. |
| [dea_integration](dea_integration/README.md) | Screening, rate limiting, topology hiding, admin state and metrics for three partners. |
| [dbg_msg_timings](dbg_msg_timings/README.md) | Request/answer timings and queue statistics. |
| [rt_deny_by_size](rt_deny_by_size/README.md) | Oversized messages are rejected. |
| [rt_ereg](rt_ereg/README.md) | A regular expression changes peer preference. |
| [rt_hide_oh](rt_hide_oh/README.md) | The gateway rewrites Origin-Host. |
| [rt_ignore_dh](rt_ignore_dh/README.md) | Destination-Host is ignored for routing. |
| [rt_load_balance](rt_load_balance/README.md) | Both backends receive traffic. |
| [rt_redirect](rt_redirect/README.md) | Normal message flow with redirect handling enabled. |
| [rt_session_bind](rt_session_bind/README.md) | Requests with the same Session-Id stay on one backend. |
| [dra_perf](dra_perf/README.md) | Throughput and latency through a relay. |
| [dea_perf](dea_perf/README.md) | Compare a plain relay and an edge agent against the same backend. |
| [endurance](endurance/README.md) | Failover, recovery, network partition, overload and resource use. |
| [dea_soak](dea_soak/README.md) | Sustained traffic, connection churn, burst delivery and idle resource recovery. |

Run all default profiles sequentially, stopping at the first failure:

```sh
(
  set -e
  for suite in tests/*/Makefile; do
    make -C "$(dirname "$suite")" build test
  done
)
```

[CI](../.github/workflows/ci.yml) runs these suites independently on pull
requests to `main`, manual runs and Mondays at 04:17 UTC. Pushes to `main`
run the Go and lint jobs only. The Go jobs publish per-package coverage in
the run summary. The Go 1.24 job also runs the microbenchmarks.

## Interpret load results

| Default profile | Offered load | Pass criteria |
| --- | --- | --- |
| DRA performance | 1,000 req/s for 10 s, 10 connections | Every worker connects and every sent request gets a successful CCA. |
| DEA performance | Same load per arm, after warmup | Same client checks, plus backend delivery and edge-control checks. |
| Endurance | 500 req/s, 20 s phases; 3,000 req/s burst | All executed checks pass. Confirm the partition and recovery phases ran. |
| DEA soak | 1,000 req/s for 120 s, 8 churn cycles, 5,000 req/s burst | Full steady/churn delivery, at least 60% burst delivery and resource recovery. |

The performance suites use `diameterbench --strict`. The rate is a target,
not a guarantee: compare **answers to requests actually sent**, not to rate
times duration. Workers stop sending at the deadline and wait up to two
seconds for outstanding answers. The fault-injection and soak suites use
phase-specific checks instead; a Diameter error answer is not proof that the
backend processed a request.

For a shorter run, use `make -C tests/dea_soak build quick`. The performance
and endurance suites also offer `quick` and `stress`; the soak suite offers
`long`. These are alternatives to the default CI profiles.

## Investigate a failure

1. Check the commit and job name on the PR. A later successful run does not
   explain a previous failure. Save the failed phase and counters.
2. Rebuild and rerun that suite. For example, `make -C tests/dra build manual`
   leaves the nodes running for inspection. Use `docker ps` and
   `docker exec -it CONTAINER_ID bash` in another terminal to inspect `/tmp/*.log`.
3. For missing answers, compare the client totals with relay request, answer
   and error counters and backend dispatch totals. Check `diameter_peer_up`
   during traffic, not just after the benchmark disconnects.

When adding a suite, include `build` and `test` targets, return a nonzero
exit status on a partial pass, and update the CI matrix and table above.
