# Two-relay DRA test

Run five godiam processes in one Docker container. The test checks whether a
request reaches an answering peer across two Diameter Routing Agents (DRAs)
and whether the reply makes it back to the client.

## Run

From the repository root:

```sh
make -C tests/dra build test
```

The [entrypoint](entrypoint.sh) starts the nodes and `peer2` sends a
request automatically. No separate client or signal is required. The
[test script](test.sh) requires **5/5** checks: live processes, client send,
forwarding by `dra2`, routing by `dra1` and an answer at `peer2`.
A partial pass returns a nonzero status.

## Message path

```text
peer2:3872 --> dra2:3869 --> dra1:3868 --> peer11:3870 or peer12:3871
backend.realm                access.realm
```

1. [peer2](conf/peer2.yaml) uses `test_app` to send command 272 with test
   Application-ID **9999**, not the standard Credit-Control Application-ID 4.
   It sets Destination-Host to `dra1.access.realm` and Destination-Realm
   to `access.realm`.
2. [dra2](conf/dra2.yaml) drops Destination-Host with `rt_rewrite` and
   forwards the request using its `access.realm` route. Without that rewrite,
   `dra1` would treat the request as local.
3. [dra1](conf/dra1.yaml) uses dynamic realm peers to choose
   [peer11](conf/peer11.yaml) or [peer12](conf/peer12.yaml).
4. The answer follows the reverse path. Each relay restores the Hop-by-Hop
   ID used by the previous hop. See [how godiam routes a message](../../docs/dra-reference.md#how-godiam-routes-a-message).

## Debugging

```sh
make -C tests/dra manual
```

This streams all five logs. In another terminal, use `docker ps` and
`docker exec -it CONTAINER_ID bash` to inspect `/tmp/dra1.log`,
`/tmp/dra2.log`, `/tmp/peer2.log`, `/tmp/peer11.log` and `/tmp/peer12.log`.
Follow the request from `peer2` and check the rewrite at `dra2` before
looking for the selected answering peer.

For a mixed relay chain, use the [freeDiameter suite](../dra_integration/README.md).
It uses different ports and a linux/amd64 runtime image.
