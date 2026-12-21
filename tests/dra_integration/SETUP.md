# Set up the godiam + freeDiameter test

From the repository root, with Docker running:

```sh
make -C tests/dra_integration build test
```

The [Dockerfile](Dockerfile) builds godiam and copies it into the linux/amd64
`haoli1/freediameter:latest` image. On an arm64 host, use emulation or an
[amd64 Docker context](README.md#prerequisites). No host port forwarding
or additional loopback aliases are required.

For interactive diagnosis, run `make -C tests/dra_integration manual`.
See the [connection targets](README.md#connection-targets) and
[debugging guide](README.md#debugging). The configuration is copied into the
image at build time, so rebuild after editing [conf/](conf/).

Only **5/5** passes. A `PARTIALLY PASSED` message still means exit code 1.
See [what a pass means](README.md#what-a-pass-means) for the five checks
and the distinction between a returned answer and application success.
