# Insert a command without running it

`histdx pick` is the shell hand-off. It opens a compact picker, then writes the
selected command to **stdout**. It never executes the command.

That distinction matters:

```sh
histdx pick
```

run directly only prints the selection. It does **not** edit your prompt line.
To put the command on the line, zsh needs a small widget that captures stdout
and assigns it to `BUFFER`.

## The quickest zsh setup

```sh
histdx init --write --keys
```

This installs the picker and binds it to **Up** and **Ctrl-R**. At the prompt:

1. Press Up or Ctrl-R
2. Search and select
3. Press `enter` in the picker
4. The command appears on the prompt, ready to edit
5. Press `enter` again to run it

`--keys` replaces your normal Up/Ctrl-R bindings. Do not combine it with
Atuin's keybindings.

## One command: keep Up/Ctrl-R, add a picker key

If you want the capture hook plus a separate picker binding, use
`--insert-key`:

```sh
histdx init --write --insert-key '^X^P'
```

That adds `Ctrl-X Ctrl-P` without touching Up or Ctrl-R. Reload the shell or
open a new terminal, then press `Ctrl-X Ctrl-P` at the prompt.

`--insert-key` accepts zsh key notation such as `^X^P` or `^[[A`.
`^X^P` is unbound in a default zsh emacs keymap; check with:

```sh
bindkey '^X^P'
```

If you already have a histdx block, `histdx init --write --insert-key '^X^P'`
replaces it with the capture hook plus the custom picker binding. To keep
Atuin as the only recorder, do not install the capture hook — use the manual
snippet below or `histdx init --remove` first.

## Atuin users, or anyone who wants a different key

Do **not** use `--keys`. Bind a separate key at the end of `~/.zshrc`, after
Atuin's initialization:

```zsh
__histdx_insert() {
  local cmd
  cmd=$(histdx pick --query "$BUFFER") || return
  BUFFER=$cmd
  CURSOR=${#BUFFER}
  zle reset-prompt
}
zle -N __histdx_insert
bindkey '^X^P' __histdx_insert
```

Then reload the shell:

```sh
source ~/.zshrc
```

At the prompt, press **Ctrl-X Ctrl-P**. Atuin keeps its normal Up and Ctrl-R
behavior.

`^X^P` is unbound in a default zsh emacs keymap. Check before changing it:

```sh
bindkey '^X^P'
```

If it prints an existing widget instead of `undefined-key`, choose another
sequence, such as `^X^G`, and update the `bindkey` line.

If you use vi keybindings, bind the insert keymap too:

```zsh
bindkey -M viins '^X^P' __histdx_insert
```

## What is actually happening

`histdx pick` writes its UI to `/dev/tty`, so command substitution only captures
the selected command:

```zsh
cmd=$(histdx pick --query "$BUFFER") || return
```

The shell widget then does the insertion:

```zsh
BUFFER=$cmd          # replace the current prompt line
CURSOR=${#BUFFER}    # put the cursor at the end
zle reset-prompt     # redraw the prompt immediately
```

A child process cannot modify the parent shell's line editor by itself. The zsh
widget is the integration point; that is why running `histdx pick` directly
only prints.

## Verify it

In a new shell, or after `source ~/.zshrc`:

```sh
bindkey '^X^P'
```

Expected:

```text
"^X^P" __histdx_insert
```

Then press `Ctrl-X` followed by `Ctrl-P` at an empty prompt. Do **not** type
`histdx pick` first.

If the picker opens and you select a command but the line does not update, the
`zle reset-prompt` line above forces the redraw. If the picker does not open at
all, check the binding output and make sure the snippet is in the shell that is
actually running.

## Troubleshooting

**Nothing happens when I press Ctrl-X Ctrl-P.**  
The current shell has not loaded the snippet. Run `source ~/.zshrc` or open a
new terminal. Confirm with `bindkey '^X^P'`.

**`bindkey` says `undefined-key`.**  
The snippet is missing or was not sourced. Add it after Atuin's init and reload.

**The picker opens but the line stays empty.**  
Add `zle reset-prompt` after setting `CURSOR`. Also make sure the selected
command is non-empty.

**I ran `histdx pick` and it only printed the command.**  
That is expected. Use the widget key at the prompt instead.

**Atuin's Ctrl-R stopped working.**  
You probably installed `histdx init --keys`. Remove the keys block, or use the
custom `^X^P` snippet above so Atuin keeps Up/Ctrl-R.

**The widget cannot find `histdx`.**  
Use an absolute path in the function:

```zsh
cmd=$(/opt/homebrew/bin/histdx pick --query "$BUFFER") || return
```

## Clipboard vs insertion

These are different actions:

- **Copy to clipboard:** `y` in a TUI detail/search screen, `ctrl+y` in some
  lists. You paste manually.
- **Insert into the prompt:** `histdx pick` through the zsh widget above. The
  command is editable and not executed.

For non-interactive use, `histdx pick` can also be piped:

```sh
histdx pick | pbcopy       # macOS
histdx pick | wl-copy      # Wayland
```
