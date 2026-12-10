# TUI key migration

The new key contract takes effect as screens migrate. Context and input mode determine which actions are available; keys are not global while typing.

| Previous key / action | New key | Notes |
|---|---|---|
| `d` delete | `D` | Old `d` only teaches the new key; it never deletes. On Associations, `D` removes the link, never the object. |
| `E` edit | `e` | |
| `e` export | `ctrl+e` | Export-capable browse modes only; Apple forms retain `ctrl+e` for the editor. |
| `c` copy ID | `y` | On events, `y` copies JSON instead. |
| copy equivalent CLI | `Y` | Where valid. |
| `d` dashboard on Home | `F2` | |
| `c` dashboard settings | `,` | |
| horizontal arrows | `h` / `l` or arrows | Outside text input. |
| event explain | `x` | Unchanged; not export. |
| back / home | `ctrl+o` / `H` | Browse only; respect dirty or in-progress work. |

## Temporary aliases

For the first release with these mappings, `c` for copy ID, `E` for edit, `d` on Home for the dashboard, and `c` on the dashboard for settings are unadvertised aliases. They show a migration flash and execute only the corresponding new action. In delete contexts, `d` is **not** an alias: it shows “Delete moved to D” and does nothing. Context resolves `c` and `d`; a key must never dispatch two actions.

Remove these temporary aliases in the next release after the first release containing the migrated keys. Retain the safe `d` teaching behavior until it can be removed without restoring destructive behavior. Filters keep `j`/`k` literal, and `y` confirms only in an explicit modal.
