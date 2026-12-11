package analyze

import (
	"strconv"
	"strings"
)

// Line is one decoded piece of a command.
type Line struct {
	Token   string
	Meaning string
	Kind    int // 0 tool, 1 subcommand, 2 flag, 3 value
}

// Explain decodes a command heuristically: known tools, known subcommands and
// common flags. It is deliberately honest — unknown flags say so rather than
// inventing behaviour.
func Explain(cmd string) []Line {
	tokens := Tokenize(cmd)
	if len(tokens) == 0 {
		return nil
	}
	tool := ToolOf(cmd)
	out := []Line{{Token: tool, Meaning: toolMeaning(tool), Kind: 0}}
	if tool == "?" {
		return out
	}
	seenTool := false
	flags := 0
	// A subcommand group's next word is its own verb, not a top-level subcommand
	// (e.g. `git remote add` is not `git add`).
	groups := map[string]bool{"remote": true, "config": true, "stash": true, "tag": true,
		"branch": true, "worktree": true, "submodule": true, "notes": true, "volume": true,
		"network": true, "container": true, "image": true, "system": true, "context": true}
	prev := ""
	for _, tok := range tokens {
		if tok == "|" || tok == "&&" || tok == "||" || tok == ";" {
			out = append(out, Line{Token: tok, Meaning: "then run next command", Kind: 3})
			prev = ""
			continue
		}
		if !seenTool {
			if tok == tool || strings.HasSuffix(tok, "/"+tool) {
				seenTool = true
			}
			continue
		}
		if strings.Contains(tok, "=") && !strings.HasPrefix(tok, "-") {
			out = append(out, Line{Token: tok, Meaning: "environment / value", Kind: 3})
			prev = tok
			continue
		}
		if strings.HasPrefix(tok, "-") && tok != "-" {
			if flags >= 6 {
				continue
			}
			flags++
			name, val := splitFlag(tok)
			out = append(out, Line{Token: name, Meaning: flagMeaning(tool, name), Kind: 2})
			if val != "" {
				out = append(out, Line{Token: val, Meaning: "value", Kind: 3})
			}
			prev = name
			continue
		}
		if groups[prev] {
			out = append(out, Line{Token: tok, Meaning: "argument", Kind: 3})
			prev = tok
			continue
		}
		if m := subcmdMeaning(tool, tok); m != "" {
			out = append(out, Line{Token: tok, Meaning: m, Kind: 1})
			prev = tok
			continue
		}
		switch {
		case tok == "[redacted]":
			out = append(out, Line{Token: tok, Meaning: "secret removed at capture time", Kind: 3})
		case looksLikePath(tok):
			out = append(out, Line{Token: tok, Meaning: "path", Kind: 3})
		case isNumber(tok):
			out = append(out, Line{Token: tok, Meaning: "number", Kind: 3})
		default:
			out = append(out, Line{Token: tok, Meaning: "argument", Kind: 3})
		}
		if len(out) >= 12 {
			break
		}
	}
	return out
}

// Tokenize splits a command respecting single and double quotes and keeping
// shell operators as their own tokens.
func Tokenize(cmd string) []string {
	var out []string
	var b strings.Builder
	var quote rune
	flush := func() {
		if b.Len() > 0 {
			out = append(out, b.String())
			b.Reset()
		}
	}
	runes := []rune(cmd)
	for i := 0; i < len(runes); i++ {
		c := runes[i]
		if quote != 0 {
			if c == quote {
				quote = 0
				continue
			}
			if c == '\\' && quote == '"' && i+1 < len(runes) {
				i++
				b.WriteRune(runes[i])
				continue
			}
			b.WriteRune(c)
			continue
		}
		switch c {
		case '\'', '"':
			quote = c
		case ' ', '\t', '\n':
			flush()
		case '|', ';':
			flush()
			out = append(out, string(c))
		case '&':
			flush()
			if i+1 < len(runes) && runes[i+1] == '&' {
				i++
				out = append(out, "&&")
			} else {
				out = append(out, "&")
			}
		default:
			b.WriteRune(c)
		}
	}
	flush()
	return out
}

func splitFlag(tok string) (string, string) {
	if i := strings.IndexByte(tok, '='); i > 0 {
		return tok[:i], tok[i+1:]
	}
	return tok, ""
}

func isNumber(s string) bool {
	_, err := strconv.ParseFloat(strings.TrimSuffix(s, "s"), 64)
	return err == nil
}

func looksLikePath(s string) bool {
	return strings.Contains(s, "/") || strings.HasPrefix(s, "~") || strings.HasPrefix(s, ".") ||
		strings.Contains(s, "://")
}

func flagMeaning(tool, flag string) string {
	if m, ok := toolFlags[tool][flag]; ok {
		return m
	}
	if m, ok := flags[flag]; ok {
		return m
	}
	// Combined short flags: -it -> -i + -t
	if strings.HasPrefix(flag, "-") && !strings.HasPrefix(flag, "--") && len(flag) > 2 {
		var parts []string
		for _, c := range flag[1:] {
			f := "-" + string(c)
			if m, ok := toolFlags[tool][f]; ok {
				parts = append(parts, f+" "+m)
			} else if m, ok := flags[f]; ok {
				parts = append(parts, f+" "+m)
			}
		}
		if len(parts) > 0 {
			return strings.Join(parts, ", ")
		}
	}
	return "flag (see " + tool + " --help)"
}

func subcmdMeaning(tool, tok string) string {
	if m, ok := subcmds[tool][tok]; ok {
		return m
	}
	return ""
}

func toolMeaning(tool string) string {
	if m, ok := toolDesc[tool]; ok {
		return m
	}
	return "command"
}

var toolDesc = map[string]string{
	"ls": "list directory contents", "lsd": "list directory contents (lsd)", "eza": "list directory contents",
	"cd": "change directory", "pwd": "print working directory", "cp": "copy files", "mv": "move/rename files",
	"rm": "remove files", "mkdir": "create directory", "touch": "create/update file timestamps",
	"cat": "print file contents", "less": "page through a file", "head": "first lines", "tail": "last lines",
	"grep": "search text with regular expressions", "rg": "ripgrep: fast recursive text search",
	"find": "walk a directory tree", "fd": "fast file finder", "sed": "stream editor", "awk": "text processing",
	"jq": "query and transform JSON", "yq": "query and transform YAML",
	"git": "version control", "gh": "GitHub CLI", "docker": "container runtime", "podman": "container runtime",
	"docker-compose": "multi-container apps", "kubectl": "Kubernetes control", "helm": "Kubernetes packages",
	"terraform": "infrastructure as code", "ansible": "configuration management", "make": "run Makefile targets",
	"go": "Go toolchain", "cargo": "Rust toolchain", "npm": "Node package manager", "pnpm": "Node package manager",
	"yarn": "Node package manager", "node": "Node.js", "python": "Python interpreter", "python3": "Python interpreter",
	"pip": "Python package manager", "uv": "Python package manager", "poetry": "Python packaging",
	"brew": "Homebrew package manager", "apt": "Debian package manager", "dnf": "Fedora package manager",
	"systemctl": "systemd service control", "journalctl": "systemd logs", "ps": "list processes",
	"kill": "send signal to a process", "killall": "signal processes by name", "top": "process monitor",
	"htop": "process monitor", "lsof": "list open files/ports", "netstat": "network connections",
	"ss": "socket statistics", "curl": "HTTP client", "wget": "HTTP downloader", "ssh": "remote shell",
	"scp": "copy over SSH", "rsync": "sync files", "tar": "archive files", "zip": "create zip archive",
	"unzip": "extract zip archive", "chmod": "change permissions", "chown": "change owner",
	"du": "disk usage", "df": "filesystem usage", "mount": "mount filesystems", "open": "open with default app",
	"code": "VS Code", "nvim": "Neovim", "vim": "Vim", "tmux": "terminal multiplexer",
	"ffmpeg": "audio/video conversion", "sqlite3": "SQLite shell", "psql": "PostgreSQL client",
	"mysql": "MySQL client", "redis-cli": "Redis client", "openssl": "crypto toolkit",
	"history": "shell history", "export": "set environment variable", "source": "run in current shell",
}

var flags = map[string]string{
	"-h": "show help", "--help": "show help", "-v": "verbose (or version)", "--verbose": "verbose output",
	"--version": "show version", "-V": "show version", "-q": "quiet", "--quiet": "quiet",
	"-f": "force", "--force": "force", "-y": "assume yes", "--yes": "assume yes",
	"-n": "number / count / dry-run (tool-specific)", "--dry-run": "show what would happen",
	"-r": "recursive", "--recursive": "recursive", "-R": "recursive", "-l": "long format / list",
	"-a": "all (include hidden)", "--all": "all", "-A": "almost all", "-i": "interactive (or case-insensitive)",
	"-e": "expression / execute", "-u": "user", "-p": "port / preserve", "-P": "port / physical path",
	"-d": "detach / directory / delimiter", "-t": "tag / type / tty", "-o": "output", "-O": "output (remote name)",
	"-s": "silent / summary", "-S": "SIG / size", "-k": "keep / insecure", "-x": "execute / exact",
	"-z": "compress", "-c": "command / create", "-m": "message / module", "-M": "message / mount",
	"-C": "directory", "-j": "jobs / json", "-J": "jobs", "-g": "global / group", "-G": "global",
	"-w": "word / write", "-W": "word", "-b": "background / batch", "--delete": "delete extras",
	"--no-color": "disable color", "--color": "colorize output", "--json": "machine-readable JSON",
}

var toolFlags = map[string]map[string]string{
	"docker": {
		"-d": "detached (run in background)", "--detach": "detached", "-p": "publish port host:container",
		"--publish": "publish port", "-v": "bind volume", "--volume": "bind volume", "-e": "environment variable",
		"--env": "environment variable", "--name": "container name", "-it": "interactive with a TTY",
		"-i": "interactive", "-t": "allocate TTY", "--rm": "remove on exit", "-f": "force",
		"--build": "rebuild before start", "-u": "run as user", "--network": "network to join",
		"--entrypoint": "override entrypoint", "-w": "working directory",
	},
	"git": {
		"-m": "commit message", "-a": "all tracked files", "-p": "patch (interactive hunks)",
		"-u": "set upstream", "--amend": "rewrite last commit", "--force": "overwrite remote",
		"--hard": "discard changes", "--soft": "keep changes staged", "--mixed": "keep changes unstaged",
		"--no-verify": "skip hooks", "-b": "new branch name", "-d": "delete branch", "-D": "force delete",
		"--stat": "show diffstat", "--oneline": "one line per commit", "--graph": "draw graph",
		"--rebase": "rebase instead of merge", "--ff-only": "fast-forward only", "--all": "all branches",
		"-n": "dry run / number of commits", "--staged": "only staged changes", "--cached": "index contents",
	},
	"kubectl": {
		"-n": "namespace", "--namespace": "namespace", "-o": "output format", "--output": "output format",
		"-f": "manifest file", "--filename": "manifest file", "-w": "watch", "--watch": "watch",
		"-l": "label selector", "--selector": "label selector", "--all-namespaces": "every namespace",
		"-c": "container", "--container": "container", "--context": "kube context", "--dry-run": "preview",
		"--force": "force", "--grace-period": "shutdown grace", "-it": "interactive TTY",
	},
	"curl": {
		"-X": "HTTP method", "--request": "HTTP method", "-H": "request header", "--header": "header",
		"-d": "request body", "--data": "request body", "--data-raw": "raw body", "-o": "write to file",
		"-O": "write to remote filename", "-L": "follow redirects", "--location": "follow redirects",
		"-s": "silent", "--silent": "silent", "-S": "show errors when silent", "-k": "skip TLS verification",
		"-u": "user:password", "--user": "user:password", "-F": "multipart form field", "--form": "multipart form",
		"-I": "headers only (HEAD)", "--head": "HEAD request", "-b": "send cookie", "-c": "cookie jar",
		"-v": "verbose", "--fail": "fail on HTTP errors", "--compressed": "request compression",
	},
	"ssh": {
		"-p": "port", "-i": "identity file", "-L": "local port forward", "-R": "remote port forward",
		"-D": "SOCKS proxy", "-N": "no remote command", "-T": "no TTY", "-f": "go to background",
		"-v": "verbose", "-o": "option", "-A": "forward agent", "-J": "jump host",
	},
	"psql": {"-h": "host", "-p": "port", "-U": "user", "-d": "database", "-c": "run one command", "-f": "run file", "-l": "list databases"},
	"grep": {"-r": "recursive", "-i": "case-insensitive", "-n": "line numbers", "-E": "extended regex",
		"-v": "invert match", "-l": "files only", "-w": "whole words", "-A": "lines after", "-B": "lines before",
		"-C": "lines of context", "--include": "file glob", "--exclude": "skip glob"},
	"rg": {"-i": "case-insensitive", "-n": "line numbers", "-l": "files only", "-t": "file type",
		"-g": "glob", "-A": "after context", "-B": "before context", "-C": "context", "-F": "fixed string",
		"-w": "whole words", "--hidden": "include hidden", "--no-ignore": "ignore ignore-files"},
	"find": {"-name": "filename pattern", "-iname": "case-insensitive name", "-type": "f=file d=dir l=link",
		"-exec": "run command per result", "-maxdepth": "limit depth", "-mtime": "modified days ago",
		"-size": "size filter", "-delete": "delete matches", "-not": "negate next test"},
	"ls": {"-l": "long format", "-a": "include hidden", "-h": "human sizes", "-t": "sort by time",
		"-r": "reverse", "-S": "sort by size", "-1": "one per line", "-G": "colorize", "-d": "directory itself"},
	"tar":       {"-x": "extract", "-c": "create", "-z": "gzip", "-v": "verbose", "-f": "archive file", "-t": "list", "-C": "change directory"},
	"rsync":     {"-a": "archive mode", "-v": "verbose", "-z": "compress", "-P": "progress + resume", "--delete": "delete extras", "-n": "dry run", "-e": "remote shell", "--exclude": "skip pattern"},
	"brew":      {"--cask": "GUI app", "--formula": "CLI formula", "-f": "force", "--verbose": "verbose", "--dry-run": "preview"},
	"go":        {"-o": "output binary", "-v": "verbose", "-race": "race detector", "-tags": "build tags", "-run": "test filter", "-bench": "benchmarks"},
	"npm":       {"-g": "global", "--save-dev": "dev dependency", "-D": "dev dependency", "--production": "omit dev deps", "-f": "force"},
	"make":      {"-j": "parallel jobs", "-n": "dry run", "-B": "unconditional rebuild", "-C": "directory", "-f": "makefile"},
	"systemctl": {"--user": "user session", "--now": "start now", "--system": "system manager", "-l": "no pager truncation"},
	"jq":        {"-r": "raw strings", "-c": "compact output", "-n": "null input", "-s": "slurp", "-e": "exit on null/false"},
	"ffmpeg":    {"-i": "input file", "-c": "codec", "-c:v": "video codec", "-c:a": "audio codec", "-vf": "video filter", "-ss": "seek", "-t": "duration", "-an": "no audio", "-y": "overwrite"},
	"python":    {"-m": "run module", "-c": "run inline code", "-u": "unbuffered", "-V": "version"},
	"python3":   {"-m": "run module", "-c": "run inline code", "-u": "unbuffered", "-V": "version"},
	"kill":      {"-9": "SIGKILL (hard kill)", "-15": "SIGTERM (graceful)", "-s": "signal name"},
}

var subcmds = map[string]map[string]string{
	"docker": {
		"run": "create and start a container", "ps": "list containers", "images": "list images",
		"build": "build an image from a Dockerfile", "pull": "download an image", "push": "upload an image",
		"exec": "run a command in a running container", "logs": "container output", "compose": "multi-container apps",
		"rm": "remove container", "rmi": "remove image", "stop": "stop container", "start": "start container",
		"restart": "restart container", "inspect": "show low-level details", "stats": "live resource usage",
		"volume": "manage volumes", "network": "manage networks", "system": "docker-wide maintenance",
	},
	"git": {
		"status": "working tree status", "add": "stage changes", "commit": "record staged changes",
		"push": "upload commits", "pull": "fetch and integrate", "fetch": "download without merging",
		"log": "commit history", "diff": "show changes", "branch": "list/create branches",
		"checkout": "switch branch or restore files", "switch": "switch branch", "rebase": "replay commits",
		"merge": "join branches", "stash": "shelve changes", "reset": "move HEAD / unstage",
		"restore": "restore files", "clone": "copy a repository", "show": "inspect an object",
		"tag": "label a commit", "remote": "manage remotes", "cherry-pick": "copy a commit", "revert": "undo a commit",
		"clean": "delete untracked files", "worktree": "extra working directories", "bisect": "find a bad commit",
	},
	"kubectl": {
		"get": "list resources", "apply": "create/update from manifests", "delete": "remove resources",
		"describe": "detailed state and events", "logs": "container logs", "exec": "run a command in a pod",
		"port-forward": "forward a local port to a pod", "rollout": "manage deployments", "scale": "change replicas",
		"config": "kubeconfig management", "ctx": "switch context", "top": "resource usage",
		"create": "create a resource", "edit": "edit a resource in place", "cp": "copy files to/from a pod",
	},
	"brew": {
		"install": "install a package", "uninstall": "remove a package", "list": "installed packages",
		"services": "manage background services", "update": "refresh package metadata", "upgrade": "upgrade packages",
		"tap": "add a formula repository", "info": "package details", "doctor": "diagnose the install",
		"cleanup": "remove old versions", "search": "search packages", "deps": "show dependencies",
	},
	"go":        {"run": "compile and run", "build": "compile", "test": "run tests", "mod": "module maintenance", "get": "add a dependency", "install": "install a binary", "vet": "static checks", "fmt": "format source", "generate": "run generators", "env": "show build environment"},
	"npm":       {"install": "install dependencies", "run": "run a package script", "ci": "clean install from lockfile", "publish": "upload a package", "ls": "list installed", "update": "upgrade dependencies", "exec": "run a package binary"},
	"systemctl": {"start": "start a unit", "stop": "stop a unit", "restart": "restart a unit", "status": "unit state", "enable": "start at boot", "disable": "do not start at boot", "daemon-reload": "reload unit files", "reload": "reload config"},
	"terraform": {"init": "download providers", "plan": "preview changes", "apply": "apply changes", "destroy": "tear down", "state": "inspect state", "output": "show outputs", "import": "adopt existing resource"},
	"helm":      {"install": "install a chart", "upgrade": "upgrade a release", "list": "list releases", "uninstall": "remove a release", "repo": "manage chart repos", "template": "render manifests"},
}
