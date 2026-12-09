---
title: creep clean
description: Remove the containers, app images and networks creep left on local Docker or Podman.
---

# `creep clean`

```text
creep clean
```

Removes every container, app image and network with creep's label on the local Docker or Podman engine, from any run, for example after a killed nightly scan ([ADR 0016](https://github.com/Ludocius/creep/blob/main/docs/adr/0016-sandbox-runtime.md)). It touches nothing creep did not create and calls no model.

**Use it when** a nightly scan or a `creep reproduce` was killed before it could tear down its sandbox, or `docker ps -a` shows containers with creep's label.

## Example

```sh
creep clean
```

On a machine with neither engine it removes nothing and still exits `0`:

```output
docker: not reachable (not_found); nothing removed
podman: not reachable (not_found); nothing removed
```

**Exit codes:** `0` cleaned (or nothing to clean), `2` configuration, `3` runtime error.
