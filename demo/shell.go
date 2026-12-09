// Copyright 2026 The casbin Authors. All Rights Reserved.
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//      http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package demo

import (
	"fmt"
	"io"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	maxLineSize   = 4096
	maxScriptSize = 64 * 1024
	maxOutputSize = 256 * 1024
	maxSleep      = 30
)

// fakeShell is a shell over the in-memory file system. It never runs anything on the host:
// every command is a few lines of Go, so it is safe to give to anonymous visitors.
type fakeShell struct {
	fs      *fakeFs
	rw      io.ReadWriter
	crlf    bool
	cwd     string
	root    bool
	vars    map[string]string
	history []string
	exited  bool
	steps   int
}

func newFakeShell(fs *fakeFs, rw io.ReadWriter) *fakeShell {
	return &fakeShell{
		fs:   fs,
		rw:   rw,
		cwd:  fs.profile.home,
		vars: map[string]string{"HOME": fs.profile.home, "USER": fs.profile.user, "PATH": "/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin", "SHELL": "/bin/bash", "?": "0"},
	}
}

func (s *fakeShell) user() string {
	if s.root {
		return "root"
	}
	return s.fs.profile.user
}

func (s *fakeShell) print(text string) {
	if s.crlf {
		text = strings.ReplaceAll(text, "\n", "\r\n")
	}
	_, _ = io.WriteString(s.rw, text)
}

func (s *fakeShell) prompt() {
	p := s.fs.profile
	dir := s.cwd
	if dir == p.home || strings.HasPrefix(dir, p.home+"/") {
		dir = "~" + strings.TrimPrefix(dir, p.home)
	}
	s.print(fmt.Sprintf("\x1b[1;32m%s@%s\x1b[0m:\x1b[1;34m%s\x1b[0m$ ", p.user, p.hostname, dir))
}

// run is the interactive shell of a terminal.
func (s *fakeShell) run() {
	s.print(s.fs.profile.welcome)
	s.prompt()

	line := []byte{}
	historyIndex := 0
	buf := make([]byte, 256)
	for !s.exited {
		n, err := s.rw.Read(buf)
		if err != nil {
			return
		}

		for i := 0; i < n; i++ {
			b := buf[i]
			switch {
			case b == '\r' || b == '\n':
				if b == '\n' && i > 0 && buf[i-1] == '\r' {
					continue
				}
				s.print("\n")
				command := strings.TrimSpace(string(line))
				line = line[:0]
				if command != "" {
					s.history = append(s.history, command)
				}
				historyIndex = len(s.history)
				output, _ := s.runScript(command)
				s.print(output)
				if s.exited {
					return
				}
				s.prompt()
			case b == 0x7f || b == 0x08:
				if len(line) > 0 {
					_, size := utf8.DecodeLastRune(line)
					line = line[:len(line)-size]
					s.print("\b \b")
				}
			case b == 0x03:
				line = line[:0]
				s.print("^C\n")
				s.prompt()
			case b == 0x04:
				if len(line) == 0 {
					s.print("logout\n")
					return
				}
			case b == 0x0c:
				s.print("\x1b[H\x1b[2J")
				s.prompt()
				_, _ = s.rw.Write(line)
			case b == 0x1b && i+2 < n && buf[i+1] == '[':
				key := buf[i+2]
				i += 2
				if key != 'A' && key != 'B' {
					continue
				}
				if key == 'A' && historyIndex > 0 {
					historyIndex--
				} else if key == 'B' && historyIndex < len(s.history) {
					historyIndex++
				} else {
					continue
				}
				s.print("\r\x1b[K")
				s.prompt()
				line = line[:0]
				if historyIndex < len(s.history) {
					line = append(line, s.history[historyIndex]...)
				}
				_, _ = s.rw.Write(line)
			case b >= 0x20 && len(line) < maxLineSize:
				line = append(line, b)
				_, _ = s.rw.Write([]byte{b})
			}
		}
	}
}

func (s *fakeShell) resolve(path string) string {
	home := "/"
	if s.fs != nil {
		home = s.fs.profile.home
	}
	if path == "" || path == "~" {
		return home
	}
	if strings.HasPrefix(path, "~/") {
		path = home + "/" + path[2:]
	}
	if !strings.HasPrefix(path, "/") {
		path = s.cwd + "/" + path
	}

	parts := []string{}
	for _, part := range strings.Split(path, "/") {
		switch part {
		case "", ".":
		case "..":
			if len(parts) > 0 {
				parts = parts[:len(parts)-1]
			}
		default:
			parts = append(parts, part)
		}
	}
	return "/" + strings.Join(parts, "/")
}

// Parsing: words, quotes, variables, ;, &&, ||, |, redirections and here-documents.

type token struct {
	text string
	op   bool
	glob bool
}

type redirect struct {
	op     string
	target string
}

type command struct {
	args      []string
	redirects []redirect
	heredoc   *string
}

type pipeline struct {
	connector string
	commands  []*command
}

var operators = []string{"2>&1", "&>>", "2>>", "<<-", "&&", "||", ">>", "<<", "&>", "2>", ">&", ";", "|", "&", ">", "<"}

func (s *fakeShell) expandVar(script string, i int) (string, int) {
	if i+1 >= len(script) {
		return "$", i + 1
	}
	if script[i+1] == '{' {
		end := strings.IndexByte(script[i:], '}')
		if end > 0 {
			return s.vars[script[i+2:i+end]], i + end + 1
		}
	}
	if script[i+1] == '?' {
		return s.vars["?"], i + 2
	}
	j := i + 1
	for j < len(script) && (script[j] == '_' || script[j] >= 'a' && script[j] <= 'z' || script[j] >= 'A' && script[j] <= 'Z' || j > i+1 && script[j] >= '0' && script[j] <= '9') {
		j++
	}
	if j == i+1 {
		return "$", i + 1
	}
	return s.vars[script[i+1:j]], j
}

// tokenize splits a script into words and operators, and reads the bodies of here-documents.
func (s *fakeShell) tokenize(script string) ([]token, map[int]string, error) {
	tokens := []token{}
	heredocs := map[int]string{}
	pending := []int{}
	var word strings.Builder
	inWord := false
	glob := false

	flush := func() {
		if inWord {
			tokens = append(tokens, token{text: word.String(), glob: glob})
			word.Reset()
			inWord = false
			glob = false
		}
	}

	i := 0
	for i < len(script) {
		c := script[i]
		switch {
		case c == ' ' || c == '\t' || c == '\r':
			flush()
			i++
		case c == '\n':
			flush()
			tokens = append(tokens, token{text: ";", op: true})
			i++
			for _, index := range pending {
				delimiter := strings.Trim(tokens[index+1].text, "\t")
				var body strings.Builder
				for i < len(script) {
					end := strings.IndexByte(script[i:], '\n')
					line := script[i:]
					if end >= 0 {
						line = script[i : i+end]
						i += end + 1
					} else {
						i = len(script)
					}
					if strings.TrimLeft(line, "\t") == delimiter {
						break
					}
					body.WriteString(line + "\n")
				}
				heredocs[index] = body.String()
			}
			pending = pending[:0]
		case c == '#' && !inWord:
			for i < len(script) && script[i] != '\n' {
				i++
			}
		case c == '\'':
			end := strings.IndexByte(script[i+1:], '\'')
			if end < 0 {
				return nil, nil, fmt.Errorf("unexpected EOF while looking for matching `''")
			}
			word.WriteString(script[i+1 : i+1+end])
			inWord = true
			i += end + 2
		case c == '"':
			i++
			inWord = true
			for {
				if i >= len(script) {
					return nil, nil, fmt.Errorf("unexpected EOF while looking for matching `\"'")
				}
				d := script[i]
				if d == '"' {
					i++
					break
				}
				if d == '\\' && i+1 < len(script) && strings.IndexByte("\"\\$`", script[i+1]) >= 0 {
					word.WriteByte(script[i+1])
					i += 2
					continue
				}
				if d == '$' {
					value, next := s.expandVar(script, i)
					word.WriteString(value)
					i = next
					continue
				}
				word.WriteByte(d)
				i++
			}
		case c == '\\':
			if i+1 < len(script) && script[i+1] == '\n' {
				i += 2
				continue
			}
			if i+1 < len(script) {
				word.WriteByte(script[i+1])
				inWord = true
			}
			i += 2
		case c == '$':
			value, next := s.expandVar(script, i)
			word.WriteString(value)
			inWord = true
			i = next
		case c == '~' && !inWord && (i+1 == len(script) || script[i+1] == '/' || script[i+1] == ' '):
			word.WriteString(s.fs.profile.home)
			inWord = true
			i++
		case strings.IndexByte(";|&<>", c) >= 0 || c == '2' && !inWord && i+1 < len(script) && script[i+1] == '>':
			op := ""
			for _, candidate := range operators {
				if strings.HasPrefix(script[i:], candidate) {
					op = candidate
					break
				}
			}
			if op == "" {
				word.WriteByte(c)
				inWord = true
				i++
				continue
			}
			flush()
			if op == ">&" {
				op = ">&2"
				if strings.HasPrefix(script[i:], ">&2") {
					i++
				}
			}
			if op == "<<" || op == "<<-" {
				pending = append(pending, len(tokens))
			}
			tokens = append(tokens, token{text: op, op: true})
			i += len(op)
			if op == ">&2" {
				i--
			}
		default:
			word.WriteByte(c)
			inWord = true
			glob = glob || c == '*' || c == '?'
			i++
		}
	}
	flush()
	return tokens, heredocs, nil
}

func (s *fakeShell) parse(script string) ([]*pipeline, error) {
	tokens, heredocs, err := s.tokenize(script)
	if err != nil {
		return nil, err
	}

	res := []*pipeline{}
	current := &pipeline{connector: ";"}
	cmd := &command{}
	endCommand := func() error {
		if len(cmd.args) == 0 {
			if len(cmd.redirects) != 0 || cmd.heredoc != nil {
				return fmt.Errorf("syntax error: a redirection without a command")
			}
			return nil
		}
		current.commands = append(current.commands, cmd)
		cmd = &command{}
		return nil
	}
	endPipeline := func(connector string) error {
		err := endCommand()
		if err != nil {
			return err
		}
		if len(current.commands) == 0 {
			if connector == "&&" || connector == "||" {
				return fmt.Errorf("syntax error near unexpected token `%s'", connector)
			}
			current.connector = ";"
			return nil
		}
		res = append(res, current)
		current = &pipeline{connector: connector}
		return nil
	}

	for i := 0; i < len(tokens); i++ {
		t := tokens[i]
		if !t.op {
			if t.glob {
				cmd.args = append(cmd.args, s.expandGlob(t.text)...)
			} else {
				cmd.args = append(cmd.args, t.text)
			}
			continue
		}
		switch t.text {
		case ";", "&":
			err = endPipeline(";")
		case "&&", "||":
			err = endPipeline(t.text)
		case "|":
			if len(cmd.args) == 0 {
				return nil, fmt.Errorf("syntax error near unexpected token `|'")
			}
			err = endCommand()
		case "2>&1", ">&2":
			cmd.redirects = append(cmd.redirects, redirect{op: t.text})
		case "<<", "<<-":
			if i+1 >= len(tokens) || tokens[i+1].op {
				return nil, fmt.Errorf("syntax error near unexpected token `newline'")
			}
			body := heredocs[i]
			cmd.heredoc = &body
			i++
		default:
			if i+1 >= len(tokens) || tokens[i+1].op {
				return nil, fmt.Errorf("syntax error near unexpected token `newline'")
			}
			cmd.redirects = append(cmd.redirects, redirect{op: t.text, target: tokens[i+1].text})
			i++
		}
		if err != nil {
			return nil, err
		}
	}
	err = endPipeline(";")
	if err != nil {
		return nil, err
	}
	return res, nil
}

// expandGlob expands * and ? in the last part of a path, leaving the word as it is when
// nothing matches, as bash does.
func (s *fakeShell) expandGlob(word string) []string {
	dir, pattern := ".", word
	if index := strings.LastIndex(word, "/"); index >= 0 {
		dir, pattern = word[:index], word[index+1:]
		if dir == "" {
			dir = "/"
		}
	}
	if strings.ContainsAny(dir, "*?") {
		return []string{word}
	}
	re, err := regexp.Compile("^" + strings.NewReplacer(`\*`, ".*", `\?`, ".").Replace(regexp.QuoteMeta(pattern)) + "$")
	if err != nil {
		return []string{word}
	}

	s.fs.mu.Lock()
	defer s.fs.mu.Unlock()
	res := []string{}
	for _, name := range s.fs.list(s.resolve(dir)) {
		name = strings.TrimSuffix(name, "/")
		if strings.HasPrefix(name, ".") && !strings.HasPrefix(pattern, ".") || !re.MatchString(name) {
			continue
		}
		switch {
		case dir == ".":
			res = append(res, name)
		case dir == "/":
			res = append(res, "/"+name)
		default:
			res = append(res, dir+"/"+name)
		}
	}
	if len(res) == 0 {
		return []string{word}
	}
	return res
}

// runScript runs a script and returns what it printed and its exit status.
func (s *fakeShell) runScript(script string) (string, int) {
	if strings.TrimSpace(script) == "" {
		return "", 0
	}
	if len(script) > maxScriptSize {
		return "bash: the script is too long\n", 2
	}
	pipelines, err := s.parse(script)
	if err != nil {
		return "bash: " + err.Error() + "\n", 2
	}

	var out strings.Builder
	code := 0
	for _, p := range pipelines {
		if s.exited {
			break
		}
		if p.connector == "&&" && code != 0 || p.connector == "||" && code == 0 {
			continue
		}
		code = s.runPipeline(p, &out)
		s.vars["?"] = strconv.Itoa(code)
		if out.Len() > maxOutputSize {
			break
		}
	}
	return out.String(), code
}

func (s *fakeShell) runPipeline(p *pipeline, out *strings.Builder) int {
	stdin := ""
	code := 0
	for i, cmd := range p.commands {
		stdout, stderr, c := s.runCommand(cmd, stdin)
		code = c
		out.WriteString(stderr)
		if i == len(p.commands)-1 {
			out.WriteString(stdout)
		}
		stdin = stdout
	}
	return code
}

func (s *fakeShell) runCommand(cmd *command, stdin string) (string, string, int) {
	if cmd.heredoc != nil {
		stdin = *cmd.heredoc
	}
	for _, r := range cmd.redirects {
		if r.op == "<" {
			path := s.resolve(r.target)
			s.fs.mu.Lock()
			content, ok := s.fs.files[path]
			s.fs.mu.Unlock()
			if !ok {
				return "", fmt.Sprintf("bash: %s: No such file or directory\n", r.target), 1
			}
			stdin = content
		}
	}

	stdout, stderr, code := s.exec(cmd.args, stdin)

	for _, r := range cmd.redirects {
		switch r.op {
		case "2>&1":
			stdout, stderr = stdout+stderr, ""
		case ">&2":
			stdout, stderr = "", stderr+stdout
		case ">", ">>", "&>", "&>>":
			content := stdout
			if r.op == "&>" || r.op == "&>>" {
				content, stderr = stdout+stderr, ""
			}
			stdout = ""
			if msg := s.redirectTo(r.target, content, strings.HasSuffix(r.op, ">>")); msg != "" {
				return "", msg, 1
			}
		case "2>", "2>>":
			content := stderr
			stderr = ""
			if msg := s.redirectTo(r.target, content, r.op == "2>>"); msg != "" {
				return stdout, msg, 1
			}
		}
	}
	return stdout, stderr, code
}

func (s *fakeShell) redirectTo(target string, content string, appendMode bool) string {
	if target == "/dev/null" || target == "/dev/stdout" || target == "/dev/stderr" {
		return ""
	}
	path := s.resolve(target)
	s.fs.mu.Lock()
	defer s.fs.mu.Unlock()
	if s.fs.dirs[path] {
		return fmt.Sprintf("bash: %s: Is a directory\n", target)
	}
	if !s.fs.dirs[parentDir(path)] {
		return fmt.Sprintf("bash: %s: No such file or directory\n", target)
	}
	if !s.fs.profile.canWrite(path) && !s.root {
		return fmt.Sprintf("bash: %s: Permission denied\n", target)
	}
	if appendMode {
		content = s.fs.files[path] + content
	}
	if !s.fs.writeFile(path, content) {
		return fmt.Sprintf("bash: %s: No space left on device\n", target)
	}
	return ""
}

// exec runs one command: what wraps another command first, then the commands of the profile,
// then the common ones.
func (s *fakeShell) exec(args []string, stdin string) (string, string, int) {
	s.steps++
	if s.steps > 10000 {
		return "", "bash: too many commands\n", 1
	}

	for len(args) > 0 && strings.Contains(args[0], "=") && !strings.HasPrefix(args[0], "=") {
		name, value, _ := strings.Cut(args[0], "=")
		s.vars[name] = value
		args = args[1:]
	}
	if len(args) == 0 {
		return "", "", 0
	}

	name := args[0]
	switch name {
	case "sh", "bash", "dash", "zsh":
		for i := 1; i < len(args); i++ {
			if args[i] == "-c" && i+1 < len(args) {
				out, code := s.runScript(args[i+1])
				return out, "", code
			}
			if !strings.HasPrefix(args[i], "-") {
				return "", fmt.Sprintf("%s: %s: running script files is not supported in this sandbox\n", name, args[i]), 126
			}
		}
		if stdin != "" {
			out, code := s.runScript(stdin)
			return out, "", code
		}
		return "", "", 0
	case "timeout":
		i := 1
		for i < len(args) && strings.HasPrefix(args[i], "-") {
			if args[i] == "-k" || args[i] == "-s" || args[i] == "--signal" || args[i] == "--kill-after" {
				i++
			}
			i++
		}
		if i+1 >= len(args) {
			return "", "timeout: missing operand\n", 125
		}
		return s.exec(args[i+1:], stdin)
	case "sudo":
		i := 1
		for i < len(args) && strings.HasPrefix(args[i], "-") {
			switch args[i] {
			case "-i", "-s", "--login", "--shell":
				if i == len(args)-1 {
					return "", "sudo: an interactive root shell is not available in this sandbox, run the command with sudo instead\n", 1
				}
			case "-u", "-g", "-C", "-p":
				i++
			}
			i++
		}
		if !s.fs.profile.sudo {
			return "", s.fs.profile.user + " is not in the sudoers file.  This incident will be reported.\n", 1
		}
		if i >= len(args) {
			return "", "usage: sudo command\n", 1
		}
		root := s.root
		s.root = true
		stdout, stderr, code := s.exec(args[i:], stdin)
		s.root = root
		return stdout, stderr, code
	case "nohup", "time", "command", "builtin", "exec", "nice", "ionice", "stdbuf":
		rest := args[1:]
		for len(rest) > 0 && strings.HasPrefix(rest[0], "-") {
			if name == "command" && (rest[0] == "-v" || rest[0] == "-V") {
				return s.which(rest[1:], name)
			}
			rest = rest[1:]
		}
		if len(rest) == 0 {
			return "", "", 0
		}
		return s.exec(rest, stdin)
	case "env":
		rest := args[1:]
		for len(rest) > 0 && (strings.HasPrefix(rest[0], "-") || strings.Contains(rest[0], "=")) {
			rest = rest[1:]
		}
		if len(rest) == 0 {
			names := []string{}
			for k := range s.vars {
				if k != "?" {
					names = append(names, k)
				}
			}
			sort.Strings(names)
			var sb strings.Builder
			for _, k := range names {
				sb.WriteString(k + "=" + s.vars[k] + "\n")
			}
			return sb.String(), "", 0
		}
		return s.exec(rest, stdin)
	case "sleep":
		seconds, _ := strconv.ParseFloat(strings.TrimSuffix(argAt(args, 1), "s"), 64)
		time.Sleep(time.Duration(min(seconds, maxSleep) * float64(time.Second)))
		return "", "", 0
	}

	s.fs.mu.Lock()
	defer s.fs.mu.Unlock()
	if s.fs.profile.commands != nil {
		if stdout, stderr, code, ok := s.fs.profile.commands(s, args, stdin); ok {
			return stdout, stderr, code
		}
	}
	return s.common(args, stdin)
}

func argAt(args []string, i int) string {
	if i < len(args) {
		return args[i]
	}
	return ""
}

// splitFlags separates the flags of a command from its operands, "--" ending the flags.
func splitFlags(args []string) (string, []string) {
	flags := ""
	operands := []string{}
	done := false
	for _, arg := range args {
		if !done && arg == "--" {
			done = true
			continue
		}
		if !done && strings.HasPrefix(arg, "-") && len(arg) > 1 && !strings.HasPrefix(arg, "--") {
			flags += arg[1:]
			continue
		}
		if !done && strings.HasPrefix(arg, "--") {
			continue
		}
		operands = append(operands, arg)
	}
	return flags, operands
}

var knownCommands = []string{"awk", "bash", "cat", "cd", "cp", "cut", "date", "df", "diff", "echo", "env", "find", "free", "grep", "head", "hostname", "id", "less", "ls", "mkdir", "mv", "printf", "ps", "pwd", "rm", "sed", "sh", "sleep", "sort", "stat", "sudo", "tail", "tee", "test", "timeout", "touch", "uname", "uniq", "uptime", "wc", "whoami"}

func (s *fakeShell) which(names []string, how string) (string, string, int) {
	var sb strings.Builder
	code := 0
	for _, name := range names {
		if !slices.Contains(knownCommands, name) && !slices.Contains(s.fs.profile.extraCommands, name) {
			code = 1
			continue
		}
		dir := "/usr/bin/"
		if slices.Contains(s.fs.profile.sbinCommands, name) {
			dir = "/usr/sbin/"
		}
		sb.WriteString(dir + name + "\n")
	}
	return sb.String(), "", code
}

func (s *fakeShell) readInputs(name string, operands []string, stdin string) (string, string, int) {
	if len(operands) == 0 || len(operands) == 1 && operands[0] == "-" {
		return stdin, "", 0
	}
	var sb, errs strings.Builder
	code := 0
	for _, arg := range operands {
		path := s.resolve(arg)
		if content, ok := s.fs.files[path]; ok {
			sb.WriteString(content)
		} else if s.fs.dirs[path] {
			errs.WriteString(fmt.Sprintf("%s: %s: Is a directory\n", name, arg))
			code = 1
		} else {
			errs.WriteString(fmt.Sprintf("%s: %s: No such file or directory\n", name, arg))
			code = 1
		}
	}
	return sb.String(), errs.String(), code
}

func splitLines(text string) []string {
	if text == "" {
		return []string{}
	}
	return strings.Split(strings.TrimSuffix(text, "\n"), "\n")
}

func joinLines(lines []string) string {
	if len(lines) == 0 {
		return ""
	}
	return strings.Join(lines, "\n") + "\n"
}

func lineCount(args []string, flags string, def int) (int, []string) {
	n := def
	rest := []string{}
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "-n" && i+1 < len(args):
			n, _ = strconv.Atoi(strings.TrimPrefix(args[i+1], "+"))
			i++
		case strings.HasPrefix(arg, "-n"):
			n, _ = strconv.Atoi(strings.TrimPrefix(arg[2:], "+"))
		case len(arg) > 1 && arg[0] == '-' && arg[1] >= '0' && arg[1] <= '9':
			n, _ = strconv.Atoi(arg[1:])
		case strings.HasPrefix(arg, "-"):
		default:
			rest = append(rest, arg)
		}
	}
	return n, rest
}

// common runs the commands every profile has. The caller holds the lock of the file system.
func (s *fakeShell) common(args []string, stdin string) (string, string, int) {
	fs := s.fs
	name := args[0]
	flags, operands := splitFlags(args[1:])

	switch name {
	case "help":
		return "This is a sandbox: the commands are simulated and the files live in memory.\n" +
			"Available: " + strings.Join(append(append([]string{}, knownCommands...), fs.profile.extraCommands...), ", ") + "\n", "", 0
	case "true", ":":
		return "", "", 0
	case "false":
		return "", "", 1
	case "pwd":
		return s.cwd + "\n", "", 0
	case "cd":
		path := fs.profile.home
		if len(operands) > 0 {
			path = s.resolve(operands[0])
		}
		if !fs.dirs[path] {
			return "", fmt.Sprintf("bash: cd: %s: No such file or directory\n", argAt(operands, 0)), 1
		}
		s.cwd = path
		return "", "", 0
	case "export", "source", ".", "set", "unset", "alias", "hash", "trap", "ulimit", "umask", "shopt", "wait":
		for _, arg := range args[1:] {
			if k, v, ok := strings.Cut(arg, "="); ok && name == "export" {
				s.vars[k] = v
			}
		}
		return "", "", 0
	case "which", "type", "whereis":
		return s.which(operands, name)
	case "ls", "ll", "dir":
		long := name == "ll" || strings.Contains(flags, "l")
		all := name == "ll" || strings.Contains(flags, "a") || strings.Contains(flags, "A")
		if len(operands) == 0 {
			operands = []string{"."}
		}
		var sb, errs strings.Builder
		code := 0
		for _, arg := range operands {
			path := s.resolve(arg)
			if content, ok := fs.files[path]; ok {
				if long {
					sb.WriteString(fmt.Sprintf("-rw-r--r-- 1 %s %s %6d %s %s\n", fs.profile.ownerOf(path), fs.profile.ownerOf(path), len(content), fs.started.Format("Jan _2 15:04"), arg))
				} else {
					sb.WriteString(arg + "\n")
				}
				continue
			}
			if !fs.dirs[path] {
				errs.WriteString(fmt.Sprintf("ls: cannot access '%s': No such file or directory\n", arg))
				code = 2
				continue
			}
			if len(operands) > 1 {
				sb.WriteString(arg + ":\n")
			}
			entries := []string{}
			for _, entry := range fs.list(path) {
				if strings.HasPrefix(entry, ".") && !all {
					continue
				}
				entries = append(entries, entry)
			}
			if long {
				sb.WriteString(fmt.Sprintf("total %d\n", len(entries)*4))
				for _, entry := range entries {
					child := strings.TrimSuffix(path, "/") + "/" + strings.TrimSuffix(entry, "/")
					owner := fs.profile.ownerOf(child)
					if strings.HasSuffix(entry, "/") {
						sb.WriteString(fmt.Sprintf("drwxr-xr-x 2 %s %s   4096 %s %s\n", owner, owner, fs.started.Format("Jan _2 15:04"), strings.TrimSuffix(entry, "/")))
					} else {
						sb.WriteString(fmt.Sprintf("-rw-r--r-- 1 %s %s %6d %s %s\n", owner, owner, len(fs.files[child]), fs.started.Format("Jan _2 15:04"), entry))
					}
				}
			} else if len(entries) > 0 {
				names := []string{}
				for _, entry := range entries {
					names = append(names, strings.TrimSuffix(entry, "/"))
				}
				sb.WriteString(strings.Join(names, "  ") + "\n")
			}
		}
		return sb.String(), errs.String(), code
	case "cat", "less", "more", "zcat":
		content, errs, code := s.readInputs(name, operands, stdin)
		if strings.Contains(flags, "n") {
			lines := splitLines(content)
			for i, line := range lines {
				lines[i] = fmt.Sprintf("%6d\t%s", i+1, line)
			}
			content = joinLines(lines)
		}
		return content, errs, code
	case "echo":
		words := args[1:]
		newline := true
		interpret := false
		for len(words) > 0 && (words[0] == "-n" || words[0] == "-e" || words[0] == "-ne" || words[0] == "-en") {
			newline = newline && !strings.Contains(words[0], "n")
			interpret = interpret || strings.Contains(words[0], "e")
			words = words[1:]
		}
		text := strings.Join(words, " ")
		if interpret {
			text = unescape(text)
		}
		if newline {
			text += "\n"
		}
		return text, "", 0
	case "printf":
		if len(args) < 2 {
			return "", "printf: usage: printf format [arguments]\n", 2
		}
		format := unescape(args[1])
		values := args[2:]
		var sb strings.Builder
		for {
			used := 0
			text := regexp.MustCompile(`%[-0-9.]*[sdf%]`).ReplaceAllStringFunc(format, func(spec string) string {
				if spec == "%%" {
					return "%"
				}
				value := ""
				if used < len(values) {
					value = values[used]
				}
				used++
				return value
			})
			sb.WriteString(text)
			values = values[min(used, len(values)):]
			if used == 0 || len(values) == 0 {
				break
			}
		}
		return sb.String(), "", 0
	case "touch":
		for _, arg := range operands {
			path := s.resolve(arg)
			if !fs.exists(path) {
				if !fs.dirs[parentDir(path)] {
					return "", fmt.Sprintf("touch: cannot touch '%s': No such file or directory\n", arg), 1
				}
				fs.writeFile(path, "")
			}
		}
		return "", "", 0
	case "mkdir":
		for _, arg := range operands {
			path := s.resolve(arg)
			if fs.exists(path) && !strings.Contains(flags, "p") {
				return "", fmt.Sprintf("mkdir: cannot create directory '%s': File exists\n", arg), 1
			}
			if !strings.Contains(flags, "p") && !fs.dirs[parentDir(path)] {
				return "", fmt.Sprintf("mkdir: cannot create directory '%s': No such file or directory\n", arg), 1
			}
			fs.mkdirAll(path)
		}
		return "", "", 0
	case "rm", "rmdir":
		var errs strings.Builder
		code := 0
		for _, arg := range operands {
			path := s.resolve(arg)
			switch {
			case path == "/" || path == fs.profile.home && name == "rm":
				errs.WriteString(fmt.Sprintf("rm: refusing to remove '%s' in this sandbox\n", arg))
				code = 1
			case fs.dirs[path] && (name == "rmdir" || strings.ContainsAny(flags, "rR")):
				if name == "rmdir" && len(fs.list(path)) > 0 {
					errs.WriteString(fmt.Sprintf("rmdir: failed to remove '%s': Directory not empty\n", arg))
					code = 1
					continue
				}
				fs.removeAll(path)
			case fs.dirs[path]:
				errs.WriteString(fmt.Sprintf("rm: cannot remove '%s': Is a directory\n", arg))
				code = 1
			case fs.exists(path):
				delete(fs.files, path)
			case !strings.Contains(flags, "f"):
				errs.WriteString(fmt.Sprintf("%s: cannot remove '%s': No such file or directory\n", name, arg))
				code = 1
			}
		}
		return "", errs.String(), code
	case "cp", "mv", "install":
		if len(operands) < 2 {
			return "", fmt.Sprintf("%s: missing destination file operand\n", name), 1
		}
		target := s.resolve(operands[len(operands)-1])
		for _, arg := range operands[:len(operands)-1] {
			path := s.resolve(arg)
			content, ok := fs.files[path]
			if !ok {
				if fs.dirs[path] {
					return "", fmt.Sprintf("%s: -r not specified; omitting directory '%s'\n", name, arg), 1
				}
				return "", fmt.Sprintf("%s: cannot stat '%s': No such file or directory\n", name, arg), 1
			}
			dest := target
			if fs.dirs[target] {
				dest = strings.TrimSuffix(target, "/") + "/" + baseName(path)
			}
			if !fs.dirs[parentDir(dest)] {
				return "", fmt.Sprintf("%s: cannot create regular file '%s': No such file or directory\n", name, operands[len(operands)-1]), 1
			}
			fs.writeFile(dest, content)
			if name == "mv" {
				delete(fs.files, path)
			}
		}
		return "", "", 0
	case "chmod", "chown", "chgrp", "ln", "sync":
		return "", "", 0
	case "stat":
		var sb strings.Builder
		for _, arg := range operands {
			info, err := fs.stat(s.resolve(arg))
			if err != nil {
				return sb.String(), fmt.Sprintf("stat: cannot statx '%s': No such file or directory\n", arg), 1
			}
			kind := "regular file"
			if info.IsDir() {
				kind = "directory"
			}
			sb.WriteString(fmt.Sprintf("  File: %s\n  Size: %d\t\t%s\nModify: %s\n", arg, info.Size(), kind, info.ModTime().Format("2006-01-02 15:04:05.000000000 -0700")))
		}
		return sb.String(), "", 0
	case "test", "[", "[[":
		if name != "test" && len(args) > 0 {
			args = args[:len(args)-1]
		}
		ok := s.test(args[1:])
		if ok {
			return "", "", 0
		}
		return "", "", 1
	case "head", "tail":
		def := 10
		n, files := lineCount(args[1:], flags, def)
		content, errs, code := s.readInputs(name, files, stdin)
		lines := splitLines(content)
		if name == "head" {
			lines = lines[:min(n, len(lines))]
		} else {
			lines = lines[max(0, len(lines)-n):]
		}
		return joinLines(lines), errs, code
	case "wc":
		content, errs, code := s.readInputs(name, operands, stdin)
		lines := strings.Count(content, "\n")
		words := len(strings.Fields(content))
		switch {
		case flags == "l":
			return fmt.Sprintf("%d\n", lines), errs, code
		case flags == "w":
			return fmt.Sprintf("%d\n", words), errs, code
		case flags == "c":
			return fmt.Sprintf("%d\n", len(content)), errs, code
		}
		return fmt.Sprintf("%7d %7d %7d\n", lines, words, len(content)), errs, code
	case "sort":
		content, errs, code := s.readInputs(name, operands, stdin)
		lines := splitLines(content)
		sort.Strings(lines)
		if strings.Contains(flags, "r") {
			for i, j := 0, len(lines)-1; i < j; i, j = i+1, j-1 {
				lines[i], lines[j] = lines[j], lines[i]
			}
		}
		return joinLines(lines), errs, code
	case "uniq":
		content, errs, code := s.readInputs(name, operands, stdin)
		res := []string{}
		for _, line := range splitLines(content) {
			if len(res) == 0 || res[len(res)-1] != line {
				res = append(res, line)
			}
		}
		return joinLines(res), errs, code
	case "grep", "egrep", "fgrep", "rg":
		return s.grep(name, args[1:], stdin)
	case "sed":
		return s.sed(args[1:], stdin)
	case "awk":
		return s.awk(args[1:], stdin)
	case "cut":
		return s.cut(args[1:], stdin)
	case "tee":
		appendMode := strings.Contains(flags, "a")
		for _, arg := range operands {
			path := s.resolve(arg)
			if !fs.dirs[parentDir(path)] {
				return stdin, fmt.Sprintf("tee: %s: No such file or directory\n", arg), 1
			}
			content := stdin
			if appendMode {
				content = fs.files[path] + content
			}
			fs.writeFile(path, content)
		}
		return stdin, "", 0
	case "diff":
		if len(operands) < 2 {
			return "", "diff: missing operand\n", 2
		}
		a, errA, codeA := s.readInputs(name, operands[:1], stdin)
		b, errB, codeB := s.readInputs(name, operands[1:2], stdin)
		if codeA != 0 || codeB != 0 {
			return "", errA + errB, 2
		}
		if a == b {
			return "", "", 0
		}
		var sb strings.Builder
		sb.WriteString(fmt.Sprintf("--- %s\n+++ %s\n", operands[0], operands[1]))
		la, lb := splitLines(a), splitLines(b)
		for i := 0; i < max(len(la), len(lb)); i++ {
			switch {
			case i < len(la) && i < len(lb) && la[i] == lb[i]:
				sb.WriteString(" " + la[i] + "\n")
			default:
				if i < len(la) {
					sb.WriteString("-" + la[i] + "\n")
				}
				if i < len(lb) {
					sb.WriteString("+" + lb[i] + "\n")
				}
			}
		}
		return sb.String(), "", 1
	case "find":
		return s.find(args[1:])
	case "history":
		var sb strings.Builder
		for i, line := range s.history {
			sb.WriteString(fmt.Sprintf("%5d  %s\n", i+1, line))
		}
		return sb.String(), "", 0
	case "clear", "reset":
		return "\x1b[H\x1b[2J", "", 0
	case "whoami":
		return s.user() + "\n", "", 0
	case "id":
		if s.root {
			return "uid=0(root) gid=0(root) groups=0(root)\n", "", 0
		}
		return fs.profile.id + "\n", "", 0
	case "hostname":
		return fs.profile.hostname + "\n", "", 0
	case "uname":
		switch {
		case strings.Contains(flags, "a"):
			return "Linux " + fs.profile.hostname + " 6.8.0-45-generic #45-Ubuntu SMP PREEMPT_DYNAMIC x86_64 x86_64 x86_64 GNU/Linux\n", "", 0
		case strings.Contains(flags, "r"):
			return "6.8.0-45-generic\n", "", 0
		case strings.Contains(flags, "m"):
			return "x86_64\n", "", 0
		}
		return "Linux\n", "", 0
	case "date":
		return time.Now().UTC().Format("Mon Jan _2 15:04:05 UTC 2006") + "\n", "", 0
	case "uptime":
		return fmt.Sprintf(" %s up 12 days,  3:41,  1 user,  load average: 0.08, 0.03, 0.01\n", time.Now().UTC().Format("15:04:05")), "", 0
	case "df":
		return "Filesystem      Size  Used Avail Use% Mounted on\n/dev/vda1        40G  6.1G   32G  17% /\ntmpfs           2.0G     0  2.0G   0% /dev/shm\n", "", 0
	case "free":
		return "               total        used        free      shared  buff/cache   available\nMem:           3.8Gi       612Mi       2.6Gi       1.0Mi       650Mi       3.0Gi\nSwap:             0B          0B          0B\n", "", 0
	case "ps", "top", "htop":
		return fs.profile.processes(s), "", 0
	case "su", "passwd", "useradd", "userdel", "usermod", "visudo", "crontab", "reboot", "shutdown", "poweroff", "halt", "kill", "pkill", "killall", "mount", "umount":
		return "", fmt.Sprintf("%s: not allowed in this sandbox\n", name), 1
	case "vi", "vim", "nano", "emacs", "watch", "tmux", "screen":
		return "", fmt.Sprintf("%s: full-screen programs are not available in this sandbox, use cat and redirections to edit files\n", name), 1
	case "apt", "apt-get", "yum", "dnf", "pip", "pip3", "npm", "snap", "wget", "git", "ping", "ssh", "scp", "nc", "telnet", "dig", "nslookup", "docker", "curl":
		return "", fmt.Sprintf("%s: the sandbox has no network\n", name), 1
	case "exit", "logout":
		s.exited = true
		return "", "", 0
	}
	return "", fmt.Sprintf("bash: %s: command not found\n", name), 127
}

func unescape(text string) string {
	return strings.NewReplacer(`\n`, "\n", `\t`, "\t", `\\`, `\`, `\r`, "").Replace(text)
}

func (s *fakeShell) test(args []string) bool {
	if len(args) > 0 && args[0] == "!" {
		return !s.test(args[1:])
	}
	switch len(args) {
	case 0:
		return false
	case 1:
		return args[0] != ""
	case 2:
		path := s.resolve(args[1])
		content, isFile := s.fs.files[path]
		switch args[0] {
		case "-e":
			return s.fs.exists(path)
		case "-f", "-r", "-w":
			return isFile
		case "-d":
			return s.fs.dirs[path]
		case "-s":
			return isFile && content != ""
		case "-z":
			return args[1] == ""
		case "-n":
			return args[1] != ""
		case "-x":
			return false
		}
	case 3:
		a, b := args[0], args[2]
		x, _ := strconv.Atoi(a)
		y, _ := strconv.Atoi(b)
		switch args[1] {
		case "=", "==":
			return a == b
		case "!=":
			return a != b
		case "-eq":
			return x == y
		case "-ne":
			return x != y
		case "-lt":
			return x < y
		case "-gt":
			return x > y
		case "-le":
			return x <= y
		case "-ge":
			return x >= y
		}
	}
	return false
}

func (s *fakeShell) grep(name string, args []string, stdin string) (string, string, int) {
	flags := ""
	patterns := []string{}
	operands := []string{}
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "-e" && i+1 < len(args):
			patterns = append(patterns, args[i+1])
			i++
		case arg == "--color=auto" || arg == "--color=never" || strings.HasPrefix(arg, "--include") || strings.HasPrefix(arg, "--exclude"):
		case strings.HasPrefix(arg, "-") && len(arg) > 1 && len(patterns)+len(operands) == 0 || strings.HasPrefix(arg, "-") && len(arg) > 1 && !strings.HasPrefix(arg, "--") && len(operands) > 0:
			flags += strings.TrimLeft(arg, "-")
		default:
			if len(patterns) == 0 && !strings.Contains(flags, "e") {
				patterns = append(patterns, arg)
			} else {
				operands = append(operands, arg)
			}
		}
	}
	if len(patterns) == 0 {
		return "", "Usage: grep [OPTION]... PATTERNS [FILE]...\n", 2
	}

	expr := strings.Join(patterns, "|")
	if strings.Contains(flags, "F") || name == "fgrep" {
		quoted := []string{}
		for _, p := range patterns {
			quoted = append(quoted, regexp.QuoteMeta(p))
		}
		expr = strings.Join(quoted, "|")
	} else if !strings.Contains(flags, "E") && name != "egrep" && name != "rg" {
		expr = strings.NewReplacer(`\|`, "|", `\(`, "(", `\)`, ")", `\+`, "+", `\?`, "?").Replace(expr)
	}
	if strings.Contains(flags, "i") {
		expr = "(?i)" + expr
	}
	if strings.Contains(flags, "w") {
		expr = `\b(?:` + expr + `)\b`
	}
	re, err := regexp.Compile(expr)
	if err != nil {
		return "", fmt.Sprintf("grep: invalid pattern: %s\n", err.Error()), 2
	}

	type input struct {
		name    string
		content string
	}
	inputs := []input{}
	var errs strings.Builder
	recursive := strings.ContainsAny(flags, "rR") || name == "rg"
	if len(operands) == 0 {
		if recursive {
			operands = []string{"."}
		} else {
			inputs = append(inputs, input{content: stdin})
		}
	}
	for _, arg := range operands {
		path := s.resolve(arg)
		if content, ok := s.fs.files[path]; ok {
			inputs = append(inputs, input{name: arg, content: content})
			continue
		}
		if s.fs.dirs[path] && recursive {
			paths := []string{}
			for p := range s.fs.files {
				if strings.HasPrefix(p, strings.TrimSuffix(path, "/")+"/") {
					paths = append(paths, p)
				}
			}
			sort.Strings(paths)
			for _, p := range paths {
				shown := p
				if !strings.HasPrefix(arg, "/") {
					shown = strings.TrimPrefix(strings.TrimPrefix(p, strings.TrimSuffix(path, "/")+"/"), "")
					if arg != "." {
						shown = strings.TrimSuffix(arg, "/") + "/" + shown
					}
				}
				inputs = append(inputs, input{name: shown, content: s.fs.files[p]})
			}
			continue
		}
		if s.fs.dirs[path] {
			errs.WriteString(fmt.Sprintf("grep: %s: Is a directory\n", arg))
			continue
		}
		errs.WriteString(fmt.Sprintf("grep: %s: No such file or directory\n", arg))
	}

	showName := (len(inputs) > 1 || recursive) && !strings.Contains(flags, "h") || strings.Contains(flags, "H")
	var sb strings.Builder
	matched := false
	for _, in := range inputs {
		count := 0
		for i, line := range splitLines(in.content) {
			if re.MatchString(line) == strings.Contains(flags, "v") {
				continue
			}
			matched = true
			count++
			if strings.ContainsAny(flags, "lcq") {
				continue
			}
			if showName {
				sb.WriteString(in.name + ":")
			}
			if strings.Contains(flags, "n") {
				sb.WriteString(strconv.Itoa(i+1) + ":")
			}
			sb.WriteString(line + "\n")
		}
		if strings.Contains(flags, "l") && count > 0 {
			sb.WriteString(in.name + "\n")
		}
		if strings.Contains(flags, "c") {
			if showName {
				sb.WriteString(in.name + ":")
			}
			sb.WriteString(strconv.Itoa(count) + "\n")
		}
	}
	if strings.Contains(flags, "q") {
		sb.Reset()
	}
	code := 1
	if matched {
		code = 0
	}
	if errs.Len() > 0 && !strings.Contains(flags, "s") {
		return sb.String(), errs.String(), max(code, 2)
	}
	return sb.String(), "", code
}

var sedSubstitute = regexp.MustCompile(`^(\d+|\$)?(?:,(\d+|\$))?s(.)(.*)$`)

// sed supports substitutions, printing ranges of lines and deleting lines, and -i.
func (s *fakeShell) sed(args []string, stdin string) (string, string, int) {
	inPlace := false
	quiet := false
	scripts := []string{}
	files := []string{}
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "-e" && i+1 < len(args):
			scripts = append(scripts, args[i+1])
			i++
		case strings.HasPrefix(arg, "-i") || arg == "--in-place":
			inPlace = true
		case arg == "-n":
			quiet = true
		case arg == "-E" || arg == "-r" || arg == "--regexp-extended":
		case strings.HasPrefix(arg, "-") && len(arg) > 1:
			quiet = quiet || strings.Contains(arg, "n")
			inPlace = inPlace || strings.Contains(arg, "i")
		case len(scripts) == 0:
			scripts = append(scripts, arg)
		default:
			files = append(files, arg)
		}
	}
	if len(scripts) == 0 {
		return "", "Usage: sed [OPTION]... {script-only-if-no-other-script} [input-file]...\n", 1
	}

	apply := func(content string) (string, error) {
		lines := splitLines(content)
		for _, script := range scripts {
			for _, part := range strings.Split(script, ";") {
				part = strings.TrimSpace(part)
				if part == "" {
					continue
				}
				res, err := sedCommand(part, lines, quiet)
				if err != nil {
					return "", err
				}
				lines = res
			}
		}
		return joinLines(lines), nil
	}

	if len(files) == 0 {
		out, err := apply(stdin)
		if err != nil {
			return "", "sed: " + err.Error() + "\n", 1
		}
		return out, "", 0
	}
	var sb strings.Builder
	for _, arg := range files {
		path := s.resolve(arg)
		content, ok := s.fs.files[path]
		if !ok {
			return sb.String(), fmt.Sprintf("sed: can't read %s: No such file or directory\n", arg), 2
		}
		out, err := apply(content)
		if err != nil {
			return "", "sed: " + err.Error() + "\n", 1
		}
		if inPlace {
			if !s.fs.profile.canWrite(path) && !s.root {
				return "", fmt.Sprintf("sed: couldn't open temporary file %s/sedXXXXXX: Permission denied\n", parentDir(arg)), 4
			}
			s.fs.writeFile(path, out)
		} else {
			sb.WriteString(out)
		}
	}
	return sb.String(), "", 0
}

func sedLine(spec string, count int) int {
	if spec == "$" {
		return count
	}
	n, _ := strconv.Atoi(spec)
	return n
}

func sedCommand(script string, lines []string, quiet bool) ([]string, error) {
	if m := sedSubstitute.FindStringSubmatch(script); m != nil {
		delimiter := m[3]
		parts := strings.Split(m[4], delimiter)
		if len(parts) < 2 {
			return nil, fmt.Errorf("-e expression #1: unterminated `s' command")
		}
		pattern := strings.NewReplacer(`\(`, "(", `\)`, ")", `\+`, "+", `\|`, "|").Replace(parts[0])
		replacement := regexp.MustCompile(`\\([0-9])`).ReplaceAllString(strings.ReplaceAll(parts[1], "&", "${0}"), "$${$1}")
		options := ""
		if len(parts) > 2 {
			options = parts[2]
		}
		if strings.Contains(options, "I") {
			pattern = "(?i)" + pattern
		}
		re, err := regexp.Compile(pattern)
		if err != nil {
			return nil, fmt.Errorf("-e expression #1: %s", err.Error())
		}
		from, to := 1, len(lines)
		if m[1] != "" {
			from = sedLine(m[1], len(lines))
			to = from
		}
		if m[2] != "" {
			to = sedLine(m[2], len(lines))
		}
		res := []string{}
		for i, line := range lines {
			if i+1 >= from && i+1 <= to && re.MatchString(line) {
				if strings.Contains(options, "g") {
					line = re.ReplaceAllString(line, replacement)
				} else {
					done := false
					line = re.ReplaceAllStringFunc(line, func(match string) string {
						if done {
							return match
						}
						done = true
						return re.ReplaceAllString(match, replacement)
					})
				}
				if quiet && strings.Contains(options, "p") {
					res = append(res, line)
					continue
				}
			}
			if !quiet {
				res = append(res, line)
			}
		}
		return res, nil
	}

	if m := regexp.MustCompile(`^(\d+|\$)(?:,(\d+|\$))?([pd])$`).FindStringSubmatch(script); m != nil {
		from := sedLine(m[1], len(lines))
		to := from
		if m[2] != "" {
			to = sedLine(m[2], len(lines))
		}
		res := []string{}
		for i, line := range lines {
			in := i+1 >= from && i+1 <= to
			switch {
			case m[3] == "p" && in:
				res = append(res, line)
				if !quiet {
					res = append(res, line)
				}
			case m[3] == "d" && in:
			case !quiet:
				res = append(res, line)
			}
		}
		return res, nil
	}
	if m := regexp.MustCompile(`^/(.*)/([pd])$`).FindStringSubmatch(script); m != nil {
		re, err := regexp.Compile(m[1])
		if err != nil {
			return nil, fmt.Errorf("-e expression #1: %s", err.Error())
		}
		res := []string{}
		for _, line := range lines {
			match := re.MatchString(line)
			switch {
			case m[2] == "p" && match:
				res = append(res, line)
				if !quiet {
					res = append(res, line)
				}
			case m[2] == "d" && match:
			case !quiet:
				res = append(res, line)
			}
		}
		return res, nil
	}
	return nil, fmt.Errorf("-e expression #1: this sandbox's sed only supports s///, Np, N,Mp, Nd and /re/p")
}

// awk supports printing fields, with -F and an optional /pattern/ in front.
func (s *fakeShell) awk(args []string, stdin string) (string, string, int) {
	separator := ""
	program := ""
	files := []string{}
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "-F" && i+1 < len(args):
			separator = args[i+1]
			i++
		case strings.HasPrefix(arg, "-F"):
			separator = arg[2:]
		case program == "":
			program = arg
		default:
			files = append(files, arg)
		}
	}
	m := regexp.MustCompile(`^\s*(?:/(.*)/)?\s*\{\s*print\s*([^}]*)\}\s*$`).FindStringSubmatch(program)
	if m == nil {
		return "", "awk: this sandbox's awk only supports '{print $1, $2}' and '/pattern/ {print ...}'\n", 2
	}
	var filter *regexp.Regexp
	if m[1] != "" {
		filter = regexp.MustCompile(m[1])
	}
	content, errs, code := s.readInputs("awk", files, stdin)
	var sb strings.Builder
	for _, line := range splitLines(content) {
		if filter != nil && !filter.MatchString(line) {
			continue
		}
		fields := strings.Fields(line)
		if separator != "" {
			fields = strings.Split(line, separator)
		}
		items := strings.Split(m[2], ",")
		values := []string{}
		for _, item := range items {
			item = strings.TrimSpace(item)
			switch {
			case item == "" || item == "$0":
				values = append(values, line)
			case item == "NF":
				values = append(values, strconv.Itoa(len(fields)))
			case strings.HasPrefix(item, "$"):
				n, _ := strconv.Atoi(item[1:])
				if item == "$NF" {
					n = len(fields)
				}
				if n >= 1 && n <= len(fields) {
					values = append(values, fields[n-1])
				} else {
					values = append(values, "")
				}
			default:
				values = append(values, strings.Trim(item, "\""))
			}
		}
		sb.WriteString(strings.Join(values, " ") + "\n")
	}
	return sb.String(), errs, code
}

func (s *fakeShell) cut(args []string, stdin string) (string, string, int) {
	delimiter := "\t"
	fieldList := ""
	files := []string{}
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "-d" && i+1 < len(args):
			delimiter = args[i+1]
			i++
		case strings.HasPrefix(arg, "-d"):
			delimiter = arg[2:]
		case arg == "-f" && i+1 < len(args):
			fieldList = args[i+1]
			i++
		case strings.HasPrefix(arg, "-f"):
			fieldList = arg[2:]
		default:
			files = append(files, arg)
		}
	}
	content, errs, code := s.readInputs("cut", files, stdin)
	var sb strings.Builder
	for _, line := range splitLines(content) {
		fields := strings.Split(line, delimiter)
		values := []string{}
		for _, spec := range strings.Split(fieldList, ",") {
			n, _ := strconv.Atoi(spec)
			if n >= 1 && n <= len(fields) {
				values = append(values, fields[n-1])
			}
		}
		sb.WriteString(strings.Join(values, delimiter) + "\n")
	}
	return sb.String(), errs, code
}

func (s *fakeShell) find(args []string) (string, string, int) {
	root := "."
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		root = args[0]
		args = args[1:]
	}
	namePattern := ""
	kind := ""
	for i := 0; i+1 < len(args); i++ {
		switch args[i] {
		case "-name", "-iname":
			namePattern = args[i+1]
			i++
		case "-type":
			kind = args[i+1]
			i++
		}
	}
	path := s.resolve(root)
	if !s.fs.exists(path) {
		return "", fmt.Sprintf("find: '%s': No such file or directory\n", root), 1
	}
	matches := []string{}
	add := func(p string, dir bool) {
		if kind == "f" && dir || kind == "d" && !dir {
			return
		}
		if namePattern != "" {
			re := "^" + strings.NewReplacer(`\*`, ".*", `\?`, ".").Replace(regexp.QuoteMeta(namePattern)) + "$"
			if !regexp.MustCompile(re).MatchString(baseName(p)) {
				return
			}
		}
		shown := p
		if !strings.HasPrefix(root, "/") {
			shown = strings.TrimSuffix(root, "/") + strings.TrimPrefix(p, path)
		}
		matches = append(matches, shown)
	}
	prefix := strings.TrimSuffix(path, "/") + "/"
	if s.fs.dirs[path] {
		add(path, true)
	}
	for p := range s.fs.dirs {
		if strings.HasPrefix(p, prefix) {
			add(p, true)
		}
	}
	for p := range s.fs.files {
		if p == path || strings.HasPrefix(p, prefix) {
			add(p, false)
		}
	}
	sort.Strings(matches)
	return joinLines(matches), "", 0
}
