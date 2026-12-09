---
title: creep recipe
description: Write, check, test and install recipes, the data that adds sources, sinks and hints for one class.
---

# `creep recipe`

```text
creep recipe new <file.json>
creep recipe lint <file.json>
creep recipe test <file.json>
creep recipe add github.com/<owner>/<repo>@<commit> <clone>
```

A recipe is data, not code: source, sink and hint records for one vulnerability class, with a vulnerable and a safe fixture ([ADR 0025](https://github.com/Ludocius/creep/blob/main/docs/adr/0025-recipes.md), schema [recipe-v1.json](https://github.com/Ludocius/creep/blob/main/docs/schemas/recipe-v1.json)).

| Subcommand | What it does |
|---|---|
| `new` | Write a recipe template to the file. |
| `lint` | Check a recipe with no model call. |
| `test` | Load it through the reader and your model: its vulnerable fixture must be flagged and its safe fixture clean. |
| `add` | Install the `recipes/*.json` files of your own git clone of that repository, checked out at that full 40-hex commit. Branch names and tags are refused, and creep makes no network call. Files go to `~/.creep/recipes`, pinned by SHA-256 in `creep.lock` ([ADR 0028](https://github.com/Ludocius/creep/blob/main/docs/adr/0028-recipe-install-and-lock.md)). |

Every `scan` checks each installed recipe's checksum (a changed file exits `2`), the policy's `recipe_sources` allowlist and the recipe's fixtures before giving its hint to the reader. A recipe in the scanned repository is never loaded.

Writing recipes: the wiki's [Writing recipes](https://github.com/Ludocius/creep/wiki/Writing-recipes).

**Exit codes:** `0` written, valid, loaded or installed; `2` refused; `3` model failure (`test`).
