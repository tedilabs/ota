# VHS tape scripts

These `.tape` files drive [charmbracelet/vhs](https://github.com/charmbracelet/vhs)
to render the animated GIFs referenced from the top-level [`README.md`](../../README.md#screenshots).
They are **scripts of the boot flow only** — no real Okta tenant data is baked in.

## Regenerate

```bash
brew install vhs                              # or: go install github.com/charmbracelet/vhs@latest
export OKTA_ORG_URL="https://dev-XXXXXX.okta.com"
export OKTA_API_TOKEN="…read-only token…"
go build -o ota ./cmd/ota

for f in docs/tapes/*.tape; do
  vhs "$f"
done
```

Each tape writes its `.gif` to `docs/images/<name>.gif`, matching the paths embedded
in the top-level README's Screenshots section.

## Tape catalogue

| Tape | Demonstrates |
|---|---|
| `users_list.tape` | Boot → Users list → `/` incremental filter → `d` detail |
| `logs_tail.tape` | `:logs` command palette route → `s` tail toggle |
| `edit_form.tape` | Groups list → `e` edit modal (SCR-012) |
| `status_picker.tape` | Group Rules list → `s` status picker |

## Recording tips

- Use a Developer Free tenant with a handful of seeded users — enough to make filter
  animations look alive but nothing PII-sensitive.
- The `Theme` directive uses `Catppuccin Mocha` for consistency; swap freely if you
  prefer another dark theme.
- Keep the terminal size at 1200×720 so the GIFs sit at a readable width in GitHub's
  README render.
- If a tape stalls, bump the `Sleep` after `Enter` — first API calls can take longer
  on cold caches.
