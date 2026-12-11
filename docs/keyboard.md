# Keyboard reference

`q` quits from the timeline and catalog; `esc` goes back everywhere else. `ctrl+c` always quits. `?` opens help on most screens. `pgup` / `pgdn` page through every scrolling list.

## Timeline (default)

| Key | Action |
| --- | --- |
| `←` `→` / `h` `l` | one day |
| `↑` `↓` / `j` `k` | one week |
| `g` / `G` | first / last day with data |
| `t` | today (clamped to your range) |
| `enter` | open the day's sessions |
| `s` | timeline stream |
| `v` | review (day; `tab` in review for week) |
| `/` | search |
| `c` | catalog |
| `b` | guides |
| `y` | copy the selected day's commands |
| `?` | help |
| `q` | quit |

## Search

| Key | Action |
| --- | --- |
| type | edit the query |
| `backspace` | delete a character |
| `ctrl+u` | clear the query |
| `↑` `↓` / `ctrl+k` `ctrl+j` | move the selection |
| `ctrl+p` / `ctrl+n` | same, vi-style |
| `enter` | open the selected command |
| `ctrl+l` | label the selected command's family |
| `ctrl+y` | copy the command |
| `ctrl+s` | toggle newest-first / best-match |
| `ctrl+a` | toggle unique commands / every occurrence |
| `esc` | back to the timeline |

## Day sessions

| Key | Action |
| --- | --- |
| `j` `k` / `↑` `↓` | move between sessions |
| `g` / `G` | first / last session |
| `enter` | open the session's commands |
| `b` | save this session as a guide |
| `v` | review this day |
| `esc` / `q` | back to the timeline |
| `?` | help |

## Session or family command list

| Key | Action |
| --- | --- |
| `j` `k` / `↑` `↓` | move |
| `g` / `G` | first / last |
| `enter` | command detail |
| `y` | copy the command |
| `r` | run the command (asks first) |
| `l` | label the command's family |
| `o` | toggle newest-first / oldest-first |
| `esc` / `q` | back |
| `?` | help |

## Command detail

| Key | Action |
| --- | --- |
| `y` | copy the command |
| `r` | run it (asks first) |
| `l` | label it |
| `n` / `p` | next / previous command in time |
| `j` `k` | scroll the pane |
| `esc` / `q` | back |
| `?` | help |

## Timeline stream

| Key | Action |
| --- | --- |
| `j` `k` / `↑` `↓` | move between sessions |
| `ctrl+d` / `ctrl+u` | page down / up |
| `g` / `G` | newest / oldest |
| `enter` | open the session's commands |
| `v` | review that session's day |
| `esc` / `q` | back |
| `?` | help |

## Review

| Key | Action |
| --- | --- |
| `tab` / `w` | toggle day / week |
| `←` `→` / `h` `l` | previous / next day (or week) |
| `t` | today |
| `y` | copy the review as text |
| `esc` / `q` | back |

## Catalog

| Key | Action |
| --- | --- |
| `j` `k` / `↑` `↓` | move |
| `ctrl+d` / `ctrl+u` | page |
| `g` / `G` | first / last |
| `enter` | open the family's commands |
| `/` | filter families (below) |
| `y` | copy the selected template |
| `r` | run the template (or fill slots) |
| `l` / `e` | label: name + template |
| `x` | remove the label (asks first) |
| `a` | show / hide navigation families |
| `esc` / `q` | back to the timeline |
| `?` | help |

While filtering: type to narrow, `backspace` edits, `ctrl+u` clears, `enter` opens the selected family, `esc` stops filtering but keeps the filter.

## Guides

| Key | Action |
| --- | --- |
| `j` `k` / `↑` `↓` | move |
| `g` / `G` | first / last |
| `enter` | open the guide |
| `u` | review the open draft (when one exists) |
| `d` | remove the guide (asks first) |
| `esc` / `q` | back to the timeline |
| `?` | help |

## Guide detail

| Key | Action |
| --- | --- |
| `j` `k` / `↑` `↓` | move between steps |
| `ctrl+d` / `ctrl+u` | page |
| `g` / `G` | first / last step |
| `y` | copy the whole guide as a script |
| `Y` | copy the selected step |
| `m` | copy the guide as Markdown |
| `d` | remove the guide (asks first) |
| `esc` / `q` | back to the guide list |

## Guide form

| Key | Action |
| --- | --- |
| `tab` / `shift+tab` / `↓` `↑` | switch field (name / note) |
| `enter` | save the guide |
| `esc` | cancel |

## Draft review

Opened by `guide save`, or by `u` in the guide list while a guide is open.

| Key | Action |
| --- | --- |
| `j` `k` / `↑` `↓` | move between steps |
| `ctrl+d` / `ctrl+u` | page |
| `g` / `G` | first / last step |
| `space` | keep or drop the selected step |
| `o` | mark the step optional |
| `e` | edit the step's note |
| `n` | rename the guide |
| `i` | edit the guide's note |
| `s` / `enter` | save the guide |
| `ctrl+r` | save, replacing a guide with the same name |
| `d` | discard the draft (asks first) |
| `esc` / `q` | leave the draft open and return (or quit when opened from `guide save`) |

## Draft edit form

| Key | Action |
| --- | --- |
| type | edit the value |
| `←` `→`, `home`/`ctrl+a`, `end`/`ctrl+e` | move the cursor |
| `backspace`, `delete` | edit |
| `ctrl+u` | clear |
| `enter` | apply |
| `esc` | cancel |

## Label form

| Key | Action |
| --- | --- |
| `tab` / `shift+tab` / `↓` `↑` | switch field (name / template) |
| `←` `→` | move the cursor |
| `home` / `ctrl+a`, `end` / `ctrl+e` | start / end of field |
| `backspace`, `delete` | edit |
| `ctrl+u` | clear the field |
| `enter` | save |
| `esc` | cancel |

## Template slot picker

| Key | Action |
| --- | --- |
| `tab` / `j` | next slot |
| `shift+tab` / `k` | previous slot |
| `↑` / `↓` (or `h` / `l`) | previous / next observed value |
| `e` | type a value |
| `enter` | run (via confirmation) |
| `ctrl+y` | copy the assembled command |
| `esc` | back |
| `?` | help |

While typing a value: `enter` commits, `esc` cancels, `←` `→` move the cursor, `home`/`end`, `backspace`, `delete`, `ctrl+u` clear.

## Confirmation

| Key | Action |
| --- | --- |
| `enter` / `y` | confirm (run, or delete a label) |
| `esc` / `n` / `q` | cancel |

## Help

`esc`, `q`, `?`, `enter` or `space` closes.

## Shell picker (`histdx pick`, Up / Ctrl-R)

| Key | Action |
| --- | --- |
| type | filter; identical commands are collapsed |
| `↑` `↓` / `ctrl+k` `ctrl+j` | move |
| `enter` | insert the selected command into the shell line |
| `backspace` / `ctrl+u` | edit / clear the query |
| `esc` / `ctrl+c` | cancel, leaving the line untouched |

`enter` only inserts; press `enter` again in the shell to execute. Running `histdx pick` directly only prints to stdout — use the zsh widget, or see **[Insert a command without running it](picker.md)** for a custom key and Atuin setup.

## Global

| Flag / env | Effect |
| --- | --- |
| `--theme auto\|dark\|light\|mono` / `HISTDX_THEME` | choose the palette; `auto` detects a light or dark terminal |
| `--no-anim` | disable the reveal animation |
| `--no-color` / `NO_COLOR=1` | disable colour |
| `CLICOLOR=0` | disable colour |
| `TERM=dumb` | disable colour |

The interface is keyboard-only; mouse input is not used.

Next: **[CLI reference](commands.md)**.
