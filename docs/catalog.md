# Catalog, labels and templates

Search answers "what did I run?" The catalog answers "what can I do here?" Press `c`.

```
histdx · catalog · 43 families · 5 labeled

▌ ★ deploy api                        ×75   94%    ★ deploy api
  ★ dev stack                         ×84   91%    kubectl rollout restart
  ★ ship                              ×74   93%
  ★ ssh host                         ×450   96%    75 runs · 94% success · 2d ago
  go test                            ×326   95%    usually in ~/Code/vespid
  ssh                                ×249   93%
  git add                            ×163   95%    TEMPLATE
  git commit                         ×163   90%    kubectl rollout restart deploy/api -n prod
```

## Families

A family is **tool + verb**, derived with no configuration:

- `docker compose up -d` and `docker compose up api` → `docker compose up`
- `kubectl rollout restart deploy/api` → `kubectl rollout restart`
- `git commit -m x` → `git commit`
- `ls -la`, `make build`, `python script.py` → the tool alone, or tool + first argument where that carries meaning

Subcommand groups are understood (`compose`, `rollout`, `remote`, `config`, `volume`, `system`, `s3`, …), so the verb after them is kept.

**Navigation commands are hidden by default** (`cd`, `ls`, `pwd`, `exit`, `echo`, `export`, …). They dominate raw counts and make a catalog useless. `a` shows everything; the header says which mode you are in.

Each row shows the family, how many times it ran, and the **success rate over known exit codes**. `—` means no exit codes were recorded, not 100%.

## Labels

A label is a name and a template attached to one family.

- **One label per family.** Adding a second label for the same signature replaces the first; the CLI refuses unless you pass `--force`.
- **Names are unique.** Reusing a name for a different family is an error.
- The template may differ from the signature. That is the point: the family groups the commands, the template is what you actually run.

From the TUI: `l` (or `e`) on a catalog row opens the form. `x` removes a label after confirmation.

From the CLI:

```sh
histdx label list
histdx label add "deploy prod" "docker compose up" "docker compose -f prod.yml up -d"
histdx label add "ssh host" "ssh" "ssh {host}"
histdx label rm "docker compose up"
```

`histdx label add` refuses to silently replace a family's existing label. `--force` replaces it (the form in the TUI edits in place, so it does not need this).

## Template slots

A template can leave parts open:

```
histdx · fill · ssh

  ssh {host}

▌ host   prod-1  ×75   ↑↓ change

  VALUES
  › prod-1  ×75
    staging  ×75
    web01   ×75
```

### Syntax

- `{name}` is a slot; names may contain letters, digits, `_` and `-`.
- `${SHELL}` is left alone — that is the shell's business.
- `{% raw %}{{{% endraw %}` escapes a literal brace.
- Single-quoted braces are literal, so `awk '{print $1}'` is never a template.
- Duplicate slots are filled everywhere.

### Where the values come from

The template is compiled into a matcher whose literal parts are anchors. It is run against the exact commands in that family:

```
template: docker run -d --name {name} --restart unless-stopped {image} sleep infinity
variant:  docker run -d --name rpm-builder --restart unless-stopped almalinux:9 sleep infinity
values:   name=rpm-builder, image=almalinux:9
```

Candidates are weighted by how often each variant ran, capped at 8, sorted by use. New values appear as you use them; nothing is configured.

Matching is strict: variants with a different shape do not contribute. A template that does not match anything simply has no candidates, and you can type a value.

### Picker

| Key | Action |
| --- | --- |
| `tab` / `j` | next slot |
| `shift+tab` / `k` | previous slot |
| `↑` / `↓` (or `h` / `l`) | previous / next candidate |
| `e` | type a value (enter commits, esc cancels) |
| `enter` | run, via the normal confirmation |
| `ctrl+y` | copy the assembled command |
| `esc` | cancel |

The preview updates live, including while typing. Free-text values are shell-quoted unless the template already quotes the slot.

## Running

From the TUI, `r` on a catalog row (or a family/session command) shows the command, its directory, and waits for `enter`. Slots open the picker first. Nothing executes from a single keystroke.

From the CLI:

```sh
histdx run "deploy prod"                  # prompts for slots, shows the command, asks
histdx run "deploy prod" --print          # print the assembled command, run nothing
histdx run "ssh host" --set host=web01 --yes
histdx run --list
```

- Runs in the label's usual directory (the family's most common cwd), or `--cwd dir`.
- Without a TTY it refuses to prompt or confirm; pass `--set` and `--yes`.
- The child's exit code becomes `histdx`'s exit code.
- `--print` is the scripting primitive: `$(histdx run --print deploy)`.

A run launched by `histdx` **is** recorded: after the child exits, histdx inserts an event with source `histdx` containing the assembled command, its exit code, duration and directory. It is redacted like any other command, appears in the timeline/sessions/review, and counts toward the family's success rate. The hook skips `histdx` invocations, so there is no duplicate wrapper row.

## Orphan labels

If a labelled family disappears from history (old commands pruned, a machine change), the label still appears with a `stale` marker and can be edited or removed. Its template still works.

## Guardrails

- No auto-execution from a keystroke.
- No template language: no conditionals, defaults or loops.
- Not a snippet manager: candidates come from your history, and it is not a place to author arbitrary scripts.

Next: **[Capture](capture.md)**.
