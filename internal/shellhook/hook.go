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
	beginMarker = "# >>> hist capture >>>"
	endMarker   = "# <<< hist capture <<<"
)

// Shell is the detected login shell and its rc file.
type Shell struct {
	Name      string
	RC        string
	Supported bool
}

// Detect figures out the shell and the file hist should edit. ZDOTDIR is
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

// KeysInstalled reports whether the rc file's hist block binds the picker.
func KeysInstalled(rc string) bool {
	if rc == "" {
		return false
	}
	b, err := os.ReadFile(rc)
	return err == nil && strings.Contains(string(b), "__hist_pick")
}

// Installed reports whether the zsh rc file contains a hist capture block.
func Installed(rc string) bool {
	if rc == "" {
		return false
	}
	b, err := os.ReadFile(rc)
	return err == nil && strings.Contains(string(b), beginMarker)
}

// ZshBlock returns the rc snippet. dataDir is the fallback when HIST_DATA_DIR
// is unset at shell startup. includeKeys adds the Up/Ctrl-R picker bindings,
// using bin (the hist executable path) so it works without PATH setup.
func ZshBlock(dataDir string, includeHistory, includeKeys bool, bin string) string {
	history := ""
	if includeHistory {
		history = `# hist: raise the caps that silently truncate your history.
HISTSIZE=200000
SAVEHIST=200000
setopt EXTENDED_HISTORY INC_APPEND_HISTORY SHARE_HISTORY
`
	}
	keys := ""
	if includeKeys {
		keys = `
# hist: Up / Ctrl-R open the command picker. Installed with --keys.
typeset -g __hist_bin="${HIST_BIN:-__HIST_BIN__}"
__hist_pick() {
  local __hist_cmd
  if [[ -x $__hist_bin ]]; then
    __hist_cmd=$("$__hist_bin" pick --query "$BUFFER") || return
  else
    (( $+commands[hist] )) || return
    __hist_cmd=$(command hist pick --query "$BUFFER") || return
  fi
  [[ -n $__hist_cmd ]] || return
  BUFFER=$__hist_cmd
  CURSOR=${#BUFFER}
}
zle -N __hist_pick
bindkey '^[[A' __hist_pick
bindkey '^[OA' __hist_pick
bindkey '^R' __hist_pick
`
	}
	block := `# >>> hist capture >>>
# hist: records every command with time, exit code, duration and directory.
# Managed by "hist init". Remove with "hist init --remove".
` + history + `
zmodload zsh/datetime 2>/dev/null
typeset -g _hist_spool="${HIST_DATA_DIR:-__DATA_DIR__}/capture.log"
typeset -g _hist_armed=0 _hist_t0=0 _hist_ts=0 _hist_cmd=""
[[ -d ${_hist_spool:h} ]] || mkdir -p -- "${_hist_spool:h}" 2>/dev/null
# Create the spool private (it holds raw commands until hist redacts them).
[[ -e $_hist_spool ]] || ( umask 077; : >> "$_hist_spool" ) 2>/dev/null

__hist_preexec() {
  # Respect the shell's own "leading space hides this command" convention.
  [[ "$1" == ' '* ]] && return 0
  # Do not record hist inspecting its own history, however it was invoked.
  local __hist_first=${1%% *}
  [[ ${__hist_first:t} == hist ]] && return 0
  _hist_armed=1
  _hist_t0=$EPOCHREALTIME
  _hist_ts=$EPOCHSECONDS
  _hist_cmd=$1
}

__hist_precmd() {
  local __st=$?
  (( _hist_armed )) || return $__st
  _hist_armed=0
  local __dur=$(( (EPOCHREALTIME - _hist_t0) * 1000 ))

  local __cwd=${PWD//\\/\\\\}
  __cwd=${__cwd//$'\t'/\\t}
  __cwd=${__cwd//$'\n'/\\n}
  __cwd=${__cwd//$'\r'/\\r}

  local __cmd=${_hist_cmd//\\/\\\\}
  __cmd=${__cmd//$'\t'/\\t}
  __cmd=${__cmd//$'\n'/\\n}
  __cmd=${__cmd//$'\r'/\\r}

  print -r -- "${_hist_ts}"$'\t'"${__dur%.*}"$'\t'"${__st}"$'\t'"${__cwd}"$'\t'"${__cmd}" >> "$_hist_spool" 2>/dev/null
  # Preserve $? for the next precmd hook (prompt themes read it).
  return $__st
}

autoload -Uz add-zsh-hook
add-zsh-hook preexec __hist_preexec
add-zsh-hook precmd __hist_precmd
` + keys + `# <<< hist capture <<<`
	block = strings.ReplaceAll(block, "__DATA_DIR__", dataDir)
	block = strings.ReplaceAll(block, "__HIST_BIN__", bin)
	return block
}

// Install writes block into rc, replacing any previous hist block. It backs up
// the existing file to <rc>.hist.bak and returns that path ("" when rc did not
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
		backup = rc + ".hist.bak"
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

// Uninstall removes the hist block from rc.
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
	backup := rc + ".hist.bak." + time.Now().Format("20060102-150405")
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
	for {
		i := strings.Index(content, beginMarker)
		if i < 0 {
			return content
		}
		j := strings.Index(content[i:], endMarker)
		if j < 0 {
			return content[:i]
		}
		j += i + len(endMarker)
		for j < len(content) && (content[j] == '\n' || content[j] == '\r') {
			j++
		}
		content = content[:i] + content[j:]
	}
}

func writeAtomic(path, content string, mode os.FileMode) error {
	tmp := path + ".hist.tmp"
	if err := os.WriteFile(tmp, []byte(content), mode); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// BackupPath is where Install puts the previous rc file.
func BackupPath(rc string) string { return rc + ".hist.bak" }
