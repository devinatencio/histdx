// Package shellhook installs and removes the zsh capture hook.
package shellhook

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	beginMarker = "# >>> histdx capture >>>"
	endMarker   = "# <<< histdx capture <<<"

	// The pre-rename block is removed when installing or uninstalling, so an
	// upgrade does not leave two capture hooks running.
	legacyBeginMarker = "# >>> hist capture >>>"
	legacyEndMarker   = "# <<< hist capture <<<"
)

// Shell is the detected login shell and its rc file.
type Shell struct {
	Name      string
	RC        string
	Supported bool
}

// Detect figures out the shell and the file histdx should edit. ZDOTDIR is
// honoured because zsh reads $ZDOTDIR/.zshrc when it is set.
func Detect() Shell {
	home, _ := os.UserHomeDir()
	name := filepath.Base(os.Getenv("SHELL"))

	zshrc := filepath.Join(home, ".zshrc")
	if zd := os.Getenv("ZDOTDIR"); zd != "" {
		zshrc = filepath.Join(zd, ".zshrc")
	}
	switch {
	case strings.Contains(name, "zsh"):
		return Shell{Name: "zsh", RC: zshrc, Supported: true}
	case strings.Contains(name, "fish"):
		return Shell{Name: "fish", RC: filepath.Join(home, ".config", "fish", "config.fish")}
	case strings.Contains(name, "bash"):
		return Shell{Name: "bash", RC: filepath.Join(home, ".bashrc")}
	}
	// $SHELL may be missing (cron, containers); fall back to what exists.
	if _, err := os.Stat(zshrc); err == nil {
		return Shell{Name: "zsh", RC: zshrc, Supported: true}
	}
	bashrc := filepath.Join(home, ".bashrc")
	if _, err := os.Stat(bashrc); err == nil {
		return Shell{Name: "bash", RC: bashrc}
	}
	return Shell{Name: name, RC: ""}
}

// ValidInsertKey accepts the zsh key notation used for a custom picker binding,
// for example ^X^P or ^[[A. It deliberately rejects quoting and shell syntax so
// the sequence can be embedded in the generated rc block safely.
func ValidInsertKey(k string) bool {
	if len(k) < 2 || k[0] != '^' {
		return false
	}
	for _, r := range k[1:] {
		switch {
		case r >= 'A' && r <= 'Z',
			r >= 'a' && r <= 'z',
			r >= '0' && r <= '9',
			r == '@', r == '[', r == ']', r == '?', r == '_', r == '-', r == '~', r == '^':
		default:
			return false
		}
	}
	return true
}

// KeysInstalled reports whether the rc file's histdx block binds the picker.
func KeysInstalled(rc string) bool {
	if rc == "" {
		return false
	}
	b, err := os.ReadFile(rc)
	return err == nil && strings.Contains(string(b), "__histdx_pick")
}

// Installed reports whether the zsh rc file contains a histdx capture block.
func Installed(rc string) bool {
	if rc == "" {
		return false
	}
	b, err := os.ReadFile(rc)
	return err == nil && strings.Contains(string(b), beginMarker)
}

// LegacyInstalled reports whether the rc file still contains the pre-rename
// hist block.
func LegacyInstalled(rc string) bool {
	if rc == "" {
		return false
	}
	b, err := os.ReadFile(rc)
	return err == nil && strings.Contains(string(b), legacyBeginMarker)
}

// ZshBlock returns the rc snippet. dataDir is the fallback when HISTDX_DATA_DIR
// is unset at shell startup. includeKeys adds the Up/Ctrl-R picker bindings,
// using bin (the histdx executable path) so it works without PATH setup.
func ZshBlock(dataDir string, includeHistory, includeKeys bool, bin string) string {
	return ZshBlockWithKey(dataDir, includeHistory, includeKeys, "", bin)
}

// ZshBlockWithKey is ZshBlock plus an extra picker binding such as "^X^P". The
// custom key does not replace Up or Ctrl-R.
func ZshBlockWithKey(dataDir string, includeHistory, includeKeys bool, insertKey, bin string) string {
	history := ""
	if includeHistory {
		history = `# histdx: raise the caps that silently truncate your history.
HISTSIZE=200000
SAVEHIST=200000
setopt EXTENDED_HISTORY INC_APPEND_HISTORY SHARE_HISTORY
`
	}
	if insertKey != "" && !ValidInsertKey(insertKey) {
		insertKey = ""
	}
	keys := ""
	if includeKeys || insertKey != "" {
		bindings := ""
		if includeKeys {
			bindings += "bindkey '^[[A' __histdx_pick\n" +
				"bindkey '^[OA' __histdx_pick\n" +
				"bindkey '^R' __histdx_pick\n"
		}
		if insertKey != "" {
			bindings += "bindkey '" + insertKey + "' __histdx_pick\n"
		}
		keys = `
# histdx: command picker. Installed with --keys or --insert-key.
typeset -g __histdx_bin="${HISTDX_BIN:-__HISTDX_BIN__}"
__histdx_pick() {
  local __histdx_cmd
  if [[ -x $__histdx_bin ]]; then
    __histdx_cmd=$("$__histdx_bin" pick --query "$BUFFER") || return
  else
    (( $+commands[histdx] )) || return
    __histdx_cmd=$(command histdx pick --query "$BUFFER") || return
  fi
  [[ -n $__histdx_cmd ]] || return
  BUFFER=$__histdx_cmd
  CURSOR=${#BUFFER}
  zle reset-prompt
}
zle -N __histdx_pick
` + bindings
	}
	block := `# >>> histdx capture >>>
# histdx: records every command with time, exit code, duration and directory.
# Managed by "histdx init". Remove with "histdx init --remove".
` + history + `
zmodload zsh/datetime 2>/dev/null
typeset -g _histdx_spool="${HISTDX_DATA_DIR:-__DATA_DIR__}/capture.log"
typeset -g _histdx_armed=0 _histdx_t0=0 _histdx_ts=0 _histdx_cmd=""
[[ -d ${_histdx_spool:h} ]] || mkdir -p -- "${_histdx_spool:h}" 2>/dev/null
# Create the spool private (it holds raw commands until histdx redacts them).
[[ -e $_histdx_spool ]] || ( umask 077; : >> "$_histdx_spool" ) 2>/dev/null

__histdx_preexec() {
  # Respect the shell's own "leading space hides this command" convention.
  [[ "$1" == ' '* ]] && return 0
  # Do not record histdx inspecting its own history, however it was invoked.
  local __histdx_first=${1%% *}
  [[ ${__histdx_first:t} == histdx ]] && return 0
  _histdx_armed=1
  _histdx_t0=$EPOCHREALTIME
  _histdx_ts=$EPOCHSECONDS
  _histdx_cmd=$1
}

__histdx_precmd() {
  local __st=$?
  (( _histdx_armed )) || return $__st
  _histdx_armed=0
  local __dur=$(( (EPOCHREALTIME - _histdx_t0) * 1000 ))

  local __cwd=${PWD//\\/\\\\}
  __cwd=${__cwd//$'\t'/\\t}
  __cwd=${__cwd//$'\n'/\\n}
  __cwd=${__cwd//$'\r'/\\r}

  local __cmd=${_histdx_cmd//\\/\\\\}
  __cmd=${__cmd//$'\t'/\\t}
  __cmd=${__cmd//$'\n'/\\n}
  __cmd=${__cmd//$'\r'/\\r}

  print -r -- "${_histdx_ts}"$'\t'"${__dur%.*}"$'\t'"${__st}"$'\t'"${__cwd}"$'\t'"${__cmd}" >> "$_histdx_spool" 2>/dev/null
  # Preserve $? for the next precmd hook (prompt themes read it).
  return $__st
}

autoload -Uz add-zsh-hook
add-zsh-hook preexec __histdx_preexec
add-zsh-hook precmd __histdx_precmd
` + keys + `# <<< histdx capture <<<`
	block = strings.ReplaceAll(block, "__DATA_DIR__", dataDir)
	block = strings.ReplaceAll(block, "__HISTDX_BIN__", bin)
	return block
}

// Install writes block into rc, replacing any previous histdx block. It backs up
// the existing file to <rc>.histdx.bak and returns that path ("" when rc did not
// exist yet).
func Install(rc, block string) (string, error) {
	if rc == "" {
		return "", fmt.Errorf("no shell config file detected")
	}
	old, err := os.ReadFile(rc)
	switch {
	case err == nil:
	case os.IsNotExist(err):
	default:
		return "", err
	}
	backup := ""
	mode := os.FileMode(0o644)
	if err == nil {
		backup = rc + ".histdx.bak"
		if fi, statErr := os.Stat(rc); statErr == nil {
			mode = fi.Mode().Perm()
		}
		if writeErr := os.WriteFile(backup, old, mode); writeErr != nil {
			return "", writeErr
		}
	}

	base := strings.TrimRight(stripBlock(string(old)), "\n")
	out := block + "\n"
	if base != "" {
		out = base + "\n\n" + block + "\n"
	}
	if err := writeAtomic(rc, out, mode); err != nil {
		return "", err
	}
	return backup, nil
}

// Uninstall removes the histdx block from rc.
func Uninstall(rc string) (string, error) {
	if rc == "" {
		return "", fmt.Errorf("no shell config file detected")
	}
	old, err := os.ReadFile(rc)
	if err != nil {
		if os.IsNotExist(err) {
			return "", nil
		}
		return "", err
	}
	cleaned := strings.TrimRight(stripBlock(string(old)), "\n")
	if cleaned != "" {
		cleaned += "\n"
	}
	mode := os.FileMode(0o644)
	if fi, statErr := os.Stat(rc); statErr == nil {
		mode = fi.Mode().Perm()
	}
	backup := rc + ".histdx.bak." + time.Now().Format("20060102-150405")
	if err := os.WriteFile(backup, old, mode); err != nil {
		return "", err
	}
	if err := writeAtomic(rc, cleaned, mode); err != nil {
		return "", err
	}
	return backup, nil
}

// stripBlock removes the marker-delimited region, including one trailing blank
// line, and is safe to run on files that never contained it.
func stripBlock(content string) string {
	blocks := [][2]string{
		{beginMarker, endMarker},
		{legacyBeginMarker, legacyEndMarker},
	}
	for _, block := range blocks {
		begin, end := block[0], block[1]
		for {
			i := strings.Index(content, begin)
			if i < 0 {
				break
			}
			j := strings.Index(content[i:], end)
			if j < 0 {
				content = content[:i]
				break
			}
			j += i + len(end)
			for j < len(content) && (content[j] == '\n' || content[j] == '\r') {
				j++
			}
			content = content[:i] + content[j:]
		}
	}
	return content
}

func writeAtomic(path, content string, mode os.FileMode) error {
	tmp := path + ".histdx.tmp"
	if err := os.WriteFile(tmp, []byte(content), mode); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// BackupPath is where Install puts the previous rc file.
func BackupPath(rc string) string { return rc + ".histdx.bak" }
