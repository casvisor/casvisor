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
	"crypto/ed25519"
	"crypto/sha256"
	"crypto/subtle"
	"fmt"
	"net"
	"strings"
	"time"

	"github.com/beego/beego/logs"
	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"
)

const (
	Username = "demo"
	Password = "demo"
	// WebUsername logs in to the web server with a broken nginx, for the AI agent demo
	WebUsername = "deploy"
)

// profile is one of the machines the demo SSH server pretends to be, chosen by the user name.
type profile struct {
	user     string
	hostname string
	home     string
	id       string
	welcome  string
	sudo     bool
	// the directories the user may write without sudo, besides the home directory and /tmp
	writable      []string
	files         map[string]string
	extraCommands []string
	sbinCommands  []string
	init          func(fs *fakeFs)
	// commands runs the commands of the machine, telling whether it knew the command; the
	// caller holds the lock of the file system
	commands func(s *fakeShell, args []string, stdin string) (string, string, int, bool)
	ps       string
}

func (p *profile) canWrite(path string) bool {
	if path == p.home || strings.HasPrefix(path, p.home+"/") || path == "/tmp" || strings.HasPrefix(path, "/tmp/") {
		return true
	}
	for _, dir := range p.writable {
		if path == dir || strings.HasPrefix(path, dir+"/") {
			return true
		}
	}
	return false
}

func (p *profile) ownerOf(path string) string {
	if path == p.home || strings.HasPrefix(path, p.home+"/") {
		return p.user
	}
	return "root"
}

func (p *profile) processes(s *fakeShell) string {
	return p.ps + fmt.Sprintf("%-8s    4211  0.0  0.0   8900  4100 pts/0    R+   %s   0:00 ps aux\n", s.user(), time.Now().UTC().Format("15:04"))
}

var profiles = map[string]*profile{
	Username:    sandboxProfile,
	WebUsername: webProfile,
}

var sandboxProfile = &profile{
	user:     Username,
	hostname: "casvisor-demo",
	home:     "/home/demo",
	id:       "uid=1000(demo) gid=1000(demo) groups=1000(demo)",
	welcome:  "Welcome to Ubuntu 24.04 LTS (Casvisor demo sandbox)\n\nType 'help' to see the available commands, 'cat README.md' to get started.\n\n",
	files: map[string]string{
		"/home/demo/README.md": `# Casvisor demo

You are in a sandboxed demo shell. Nothing here touches a real server:
the file system lives in memory and is thrown away when you disconnect.

Things to try:
  ls -l, cat notes.txt, echo hello > hello.txt, grep -n Casvisor notes.txt, history, ps aux

Casvisor records this session: administrators see it in the session list
and can end it at any time.
`,
		"/home/demo/notes.txt": "Casvisor is an open-source bastion host for SSH, RDP and VNC.\nhttps://github.com/casvisor/casvisor\n",
		"/home/demo/.bashrc":   "export PS1='\\u@\\h:\\w\\$ '\n",
		"/etc/hostname":        "casvisor-demo\n",
		"/etc/os-release":      "PRETTY_NAME=\"Ubuntu 24.04 LTS\"\nNAME=\"Ubuntu\"\nVERSION_ID=\"24.04\"\nID=ubuntu\n",
		"/etc/passwd":          "root:x:0:0:root:/root:/bin/bash\ndemo:x:1000:1000:Casvisor Demo:/home/demo:/bin/bash\n",
		"/var/log/auth.log":    "Accepted password for demo from 127.0.0.1 port 51234 ssh2\n",
	},
	ps: `USER         PID %CPU %MEM    VSZ   RSS TTY      STAT START   TIME COMMAND
root           1  0.0  0.3 167300 12800 ?        Ss   Nov27   0:09 /sbin/init
root         612  0.0  0.1  15432  7900 ?        Ss   Nov27   0:00 sshd: /usr/sbin/sshd -D
demo        4180  0.0  0.1   8900  5400 pts/0    Ss   now     0:00 -bash
`,
}

// The demo SSH server never runs anything on the host: every connection gets its own
// in-memory file system with fake shells over it, so it is safe to expose to anonymous visitors.
func startSshServer(address string) error {
	seed := sha256.Sum256([]byte("casvisor demo ssh host key"))
	signer, err := ssh.NewSignerFromKey(ed25519.NewKeyFromSeed(seed[:]))
	if err != nil {
		return err
	}

	config := &ssh.ServerConfig{
		PasswordCallback: func(conn ssh.ConnMetadata, password []byte) (*ssh.Permissions, error) {
			if profiles[conn.User()] != nil && subtle.ConstantTimeCompare(password, []byte(Password)) == 1 {
				return nil, nil
			}
			return nil, fmt.Errorf("wrong password")
		},
	}
	config.AddHostKey(signer)

	listener, err := net.Listen("tcp", address)
	if err != nil {
		return err
	}

	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				logs.Error("demo ssh server: %s", err.Error())
				return
			}
			go handleSshConn(conn, config)
		}
	}()
	return nil
}

func handleSshConn(conn net.Conn, config *ssh.ServerConfig) {
	defer conn.Close()

	_ = conn.SetDeadline(time.Now().Add(time.Hour))
	sshConn, channels, requests, err := ssh.NewServerConn(conn, config)
	if err != nil {
		return
	}
	defer sshConn.Close()
	go ssh.DiscardRequests(requests)

	fs := newFakeFs(profiles[sshConn.User()])
	for newChannel := range channels {
		if newChannel.ChannelType() != "session" {
			_ = newChannel.Reject(ssh.UnknownChannelType, "only session channels are supported")
			continue
		}

		channel, channelRequests, err := newChannel.Accept()
		if err != nil {
			return
		}
		go handleSshSession(fs, channel, channelRequests)
	}
}

func sendExitStatus(channel ssh.Channel, code int) {
	_, _ = channel.SendRequest("exit-status", false, ssh.Marshal(struct{ Status uint32 }{uint32(code)}))
}

func handleSshSession(fs *fakeFs, channel ssh.Channel, requests <-chan *ssh.Request) {
	defer channel.Close()

	shell := newFakeShell(fs, channel)
	for request := range requests {
		switch request.Type {
		case "pty-req", "env", "window-change":
			_ = request.Reply(true, nil)
		case "shell":
			_ = request.Reply(true, nil)
			shell.crlf = true
			go func() {
				shell.run()
				sendExitStatus(channel, 0)
				_ = channel.Close()
			}()
		case "exec":
			_ = request.Reply(true, nil)
			var payload struct{ Command string }
			_ = ssh.Unmarshal(request.Payload, &payload)
			output, code := shell.runScript(payload.Command)
			_, _ = channel.Write([]byte(output))
			sendExitStatus(channel, code)
			return
		case "subsystem":
			var payload struct{ Name string }
			_ = ssh.Unmarshal(request.Payload, &payload)
			if payload.Name != "sftp" {
				_ = request.Reply(false, nil)
				continue
			}
			_ = request.Reply(true, nil)
			server := sftp.NewRequestServer(channel, sftp.Handlers{FileGet: fs, FilePut: fs, FileCmd: fs, FileList: fs})
			_ = server.Serve()
			_ = server.Close()
			sendExitStatus(channel, 0)
			return
		default:
			_ = request.Reply(false, nil)
		}
	}
}
