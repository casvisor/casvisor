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
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// The web server of the AI agent demo: nginx in front of a shop app answers 502, because the
// proxy_pass of the site points at port 8081 while the app listens on 8080. An agent finds it
// in the error log, fixes the config, tests it and reloads nginx.

const (
	webHostname = "shop-web-01"
	appPort     = 8080
	siteConf    = "/etc/nginx/conf.d/shop.conf"
)

var webProfile = &profile{
	user:          WebUsername,
	hostname:      webHostname,
	home:          "/home/deploy",
	id:            "uid=1001(deploy) gid=1001(deploy) groups=1001(deploy),4(adm),27(sudo),33(www-data)",
	welcome:       "Welcome to Ubuntu 24.04 LTS (Casvisor demo: the web server of a shop)\n\nThe shop at http://localhost answers 502 Bad Gateway. Type 'help' to see the available commands.\n\n",
	sudo:          true,
	writable:      []string{"/etc/nginx", "/var/www"},
	extraCommands: []string{"curl", "journalctl", "netstat", "nginx", "service", "ss", "systemctl"},
	sbinCommands:  []string{"nginx", "service"},
	files: map[string]string{
		"/home/deploy/.bashrc": "export PS1='\\u@\\h:\\w\\$ '\n",
		"/home/deploy/NOTES.md": `# shop-web-01

nginx serves https://shop.example.com and proxies to the shop app (gunicorn),
which runs as the systemd service "shop".

- site config: /etc/nginx/conf.d/shop.conf
- app config:  /srv/shop/.env
- logs:        /var/log/nginx/, journalctl -u shop

2026-12-08: moved the app from port 8081 to 8080 (see /srv/shop/CHANGELOG).
`,
		"/etc/hostname":   webHostname + "\n",
		"/etc/os-release": "PRETTY_NAME=\"Ubuntu 24.04 LTS\"\nNAME=\"Ubuntu\"\nVERSION_ID=\"24.04\"\nID=ubuntu\n",
		"/etc/passwd":     "root:x:0:0:root:/root:/bin/bash\nwww-data:x:33:33:www-data:/var/www:/usr/sbin/nologin\ndeploy:x:1001:1001:Deploy:/home/deploy:/bin/bash\nshop:x:998:998:Shop app:/srv/shop:/usr/sbin/nologin\n",
		"/etc/nginx/nginx.conf": `user www-data;
worker_processes auto;
pid /run/nginx.pid;
error_log /var/log/nginx/error.log;
include /etc/nginx/modules-enabled/*.conf;

events {
	worker_connections 768;
}

http {
	sendfile on;
	tcp_nopush on;
	types_hash_max_size 2048;
	server_tokens off;

	include /etc/nginx/mime.types;
	default_type application/octet-stream;

	ssl_protocols TLSv1.2 TLSv1.3;
	ssl_prefer_server_ciphers on;

	access_log /var/log/nginx/access.log;

	gzip on;

	include /etc/nginx/conf.d/*.conf;
	include /etc/nginx/sites-enabled/*;
}
`,
		"/etc/nginx/mime.types": `types {
	text/html html htm shtml;
	text/css css;
	application/javascript js;
	application/json json;
	image/png png;
	image/svg+xml svg;
}
`,
		siteConf: `upstream shop_app {
	server 127.0.0.1:8081;
	keepalive 16;
}

server {
	listen 80;
	listen [::]:80;
	server_name shop.example.com localhost;

	client_max_body_size 10m;

	location /static/ {
		alias /var/www/shop/static/;
		expires 7d;
	}

	location / {
		proxy_pass http://shop_app;
		proxy_http_version 1.1;
		proxy_set_header Connection "";
		proxy_set_header Host $host;
		proxy_set_header X-Real-IP $remote_addr;
		proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
		proxy_set_header X-Forwarded-Proto $scheme;
		proxy_read_timeout 60s;
	}
}
`,
		"/etc/nginx/sites-available/default": `server {
	listen 8000 default_server;
	root /var/www/html;
	index index.html;
	server_name _;
	location / {
		try_files $uri $uri/ =404;
	}
}
`,
		"/etc/systemd/system/shop.service": `[Unit]
Description=Shop app (gunicorn)
After=network.target

[Service]
User=shop
WorkingDirectory=/srv/shop
EnvironmentFile=/srv/shop/.env
ExecStart=/srv/shop/venv/bin/gunicorn --workers 3 --bind 127.0.0.1:${PORT} shop.wsgi
Restart=always

[Install]
WantedBy=multi-user.target
`,
		"/srv/shop/.env":                 "PORT=8080\nDJANGO_SETTINGS_MODULE=shop.settings.production\nDATABASE_URL=postgres://shop@db.internal:5432/shop\n",
		"/srv/shop/CHANGELOG":            "2026-12-08  Move gunicorn from port 8081 to 8080.\n2026-11-20  Upgrade to Django 5.2.\n",
		"/var/www/shop/static/site.css":  "body { font-family: system-ui, sans-serif; }\n",
		"/var/www/html/index.html":       "<!doctype html><title>Welcome to nginx!</title><h1>Welcome to nginx!</h1>\n",
		"/var/cache/nginx/proxy/0/4f/a1": "cached response\n",
		"/var/cache/nginx/proxy/3/9c/e2": "cached response\n",
		"/var/log/nginx/access.log":      "",
		"/var/log/nginx/error.log":       "",
		"/var/log/nginx/error.log.1":     "2026/12/07 23:10:02 [notice] 845#845: signal process started\n",
	},
	init: func(fs *fakeFs) {
		fs.mkdirAll("/etc/nginx/sites-enabled")
		fs.mkdirAll("/etc/nginx/modules-enabled")
		fs.nginxRunning = true
		fs.loadNginx()

		// the requests that failed since the app moved
		now := time.Now().UTC()
		for i := 6; i >= 1; i-- {
			at := now.Add(-time.Duration(i*7) * time.Minute)
			fs.logRequest(at, "/", "203.0.113.24")
		}
		fs.started = now.Add(-12 * 24 * time.Hour)
	},
	commands: webCommand,
	ps: `USER         PID %CPU %MEM    VSZ   RSS TTY      STAT START   TIME COMMAND
root           1  0.0  0.3 167300 12800 ?        Ss   Nov27   0:09 /sbin/init
root         612  0.0  0.1  15432  7900 ?        Ss   Nov27   0:00 sshd: /usr/sbin/sshd -D
root         845  0.0  0.1  55220  1580 ?        Ss   Nov27   0:00 nginx: master process /usr/sbin/nginx -g daemon on; master_process on;
www-data     846  0.0  0.1  55860  5480 ?        S    Nov27   0:03 nginx: worker process
www-data     847  0.0  0.1  55860  5480 ?        S    Nov27   0:03 nginx: worker process
shop         901  0.2  1.9 287400 76500 ?        Ss   Dec08  12:41 /srv/shop/venv/bin/python3 /srv/shop/venv/bin/gunicorn --workers 3 --bind 127.0.0.1:8080 shop.wsgi
shop         903  0.1  2.4 311200 98100 ?        S    Dec08   4:02 /srv/shop/venv/bin/python3 /srv/shop/venv/bin/gunicorn --workers 3 --bind 127.0.0.1:8080 shop.wsgi
nobody       930  0.0  0.4  27100 18000 ?        Ssl  Dec08   1:15 /usr/local/bin/node_exporter --web.listen-address=127.0.0.1:9100
`,
}

// nginx configuration: a check of the syntax and of the directives, and what the site proxies to.

var nginxDirectives = map[string]bool{}

func init() {
	for _, name := range strings.Fields(`user worker_processes pid error_log include events worker_connections multi_accept
		http sendfile tcp_nopush tcp_nodelay types_hash_max_size server_tokens types default_type ssl_protocols
		ssl_prefer_server_ciphers ssl_certificate ssl_certificate_key ssl_session_cache ssl_session_timeout ssl_ciphers
		access_log log_format gzip gzip_vary gzip_proxied gzip_types gzip_comp_level keepalive_timeout upstream server
		keepalive keepalive_requests listen server_name client_max_body_size location alias root index try_files expires
		proxy_pass proxy_http_version proxy_set_header proxy_read_timeout proxy_connect_timeout proxy_send_timeout
		proxy_buffering proxy_redirect proxy_next_upstream proxy_cache proxy_cache_path proxy_cache_valid proxy_intercept_errors
		add_header return rewrite allow deny error_page charset limit_req limit_req_zone limit_conn limit_conn_zone
		worker_rlimit_nofile open_file_cache if set autoindex stub_status http2 resolver real_ip_header set_real_ip_from`) {
		nginxDirectives[name] = true
	}
}

type nginxFile struct {
	path    string
	content string
}

// nginxFiles returns the files nginx loads, in order.
func (fs *fakeFs) nginxFiles() []nginxFile {
	res := []nginxFile{{path: "/etc/nginx/nginx.conf", content: fs.files["/etc/nginx/nginx.conf"]}}
	if content, ok := fs.files["/etc/nginx/mime.types"]; ok {
		res = append(res, nginxFile{path: "/etc/nginx/mime.types", content: content})
	}
	paths := []string{}
	for path := range fs.files {
		if strings.HasPrefix(path, "/etc/nginx/conf.d/") && strings.HasSuffix(path, ".conf") || parentDir(path) == "/etc/nginx/sites-enabled" {
			paths = append(paths, path)
		}
	}
	sort.Strings(paths)
	for _, path := range paths {
		res = append(res, nginxFile{path: path, content: fs.files[path]})
	}
	return res
}

type nginxStatement struct {
	file  string
	line  int
	words []string
	block bool
}

// parseNginx splits a file into statements, checking the braces and semicolons as nginx does.
func parseNginx(file nginxFile) ([]nginxStatement, string) {
	res := []nginxStatement{}
	words := []string{}
	var word strings.Builder
	line, start := 1, 1
	depth := 0
	inTypes := -1
	flushWord := func() {
		if word.Len() > 0 {
			if len(words) == 0 {
				start = line
			}
			words = append(words, word.String())
			word.Reset()
		}
	}
	text := file.content
	for i := 0; i < len(text); i++ {
		c := text[i]
		switch {
		case c == '#':
			for i < len(text) && text[i] != '\n' {
				i++
			}
			i--
		case c == '\n':
			flushWord()
			line++
		case c == ' ' || c == '\t' || c == '\r':
			flushWord()
		case c == '"' || c == '\'':
			end := strings.IndexByte(text[i+1:], c)
			if end < 0 {
				return nil, fmt.Sprintf("unexpected end of file, expecting \";\" or \"}\" in %s:%d", file.path, line)
			}
			word.WriteString(text[i+1 : i+1+end])
			if word.Len() == 0 {
				word.WriteString(`""`)
			}
			line += strings.Count(text[i+1:i+1+end], "\n")
			i += end + 1
		case c == ';' || c == '{':
			flushWord()
			if len(words) == 0 {
				return nil, fmt.Sprintf("unexpected \"%c\" in %s:%d", c, file.path, line)
			}
			if inTypes < 0 || c == '{' {
				res = append(res, nginxStatement{file: file.path, line: start, words: words, block: c == '{'})
			}
			if c == '{' {
				depth++
				if words[0] == "types" {
					inTypes = depth
				}
			}
			words = []string{}
		case c == '}':
			flushWord()
			if len(words) != 0 {
				return nil, fmt.Sprintf("unexpected \"}\" in %s:%d", file.path, line)
			}
			if depth == 0 {
				return nil, fmt.Sprintf("unexpected \"}\" in %s:%d", file.path, line)
			}
			if depth == inTypes {
				inTypes = -1
			}
			depth--
		default:
			word.WriteByte(c)
		}
	}
	flushWord()
	if len(words) != 0 {
		return nil, fmt.Sprintf("unexpected end of file, expecting \";\" or \"}\" in %s:%d", file.path, line)
	}
	if depth != 0 {
		return nil, fmt.Sprintf("unexpected end of file, expecting \"}\" in %s:%d", file.path, line)
	}
	return res, ""
}

type nginxConfig struct {
	upstreams map[string][]string
	proxies   []string
}

// checkNginx tests the configuration and returns what the site proxies to, or the error nginx gives.
func (fs *fakeFs) checkNginx() (*nginxConfig, string) {
	config := &nginxConfig{upstreams: map[string][]string{}}
	for _, file := range fs.nginxFiles() {
		statements, msg := parseNginx(file)
		if msg != "" {
			return nil, msg
		}
		upstream := ""
		for _, st := range statements {
			name := st.words[0]
			if !nginxDirectives[name] {
				return nil, fmt.Sprintf("unknown directive \"%s\" in %s:%d", name, st.file, st.line)
			}
			switch {
			case name == "upstream" && st.block:
				if len(st.words) != 2 {
					return nil, fmt.Sprintf("invalid number of arguments in \"upstream\" directive in %s:%d", st.file, st.line)
				}
				upstream = st.words[1]
				config.upstreams[upstream] = []string{}
			case name == "server" && !st.block && upstream != "":
				if len(st.words) < 2 {
					return nil, fmt.Sprintf("invalid number of arguments in \"server\" directive in %s:%d", st.file, st.line)
				}
				config.upstreams[upstream] = append(config.upstreams[upstream], st.words[1])
			case name == "server" && st.block:
				upstream = ""
			case name == "proxy_pass":
				if len(st.words) != 2 {
					return nil, fmt.Sprintf("invalid number of arguments in \"proxy_pass\" directive in %s:%d", st.file, st.line)
				}
				target := st.words[1]
				if !strings.HasPrefix(target, "http://") && !strings.HasPrefix(target, "https://") {
					return nil, fmt.Sprintf("invalid URL prefix in \"%s\" in %s:%d", target, st.file, st.line)
				}
				config.proxies = append(config.proxies, target)
			case name == "listen" && len(st.words) < 2:
				return nil, fmt.Sprintf("invalid number of arguments in \"listen\" directive in %s:%d", st.file, st.line)
			}
		}
	}
	for _, target := range config.proxies {
		u, err := url.Parse(target)
		if err != nil {
			return nil, fmt.Sprintf("invalid URL \"%s\"", target)
		}
		if u.Port() == "" && config.upstreams[u.Hostname()] == nil && u.Hostname() != "localhost" && net4(u.Hostname()) == "" {
			return nil, fmt.Sprintf("host not found in upstream \"%s\" in %s", u.Host, siteConf)
		}
	}
	return config, ""
}

var ipv4 = regexp.MustCompile(`^\d+\.\d+\.\d+\.\d+$`)

func net4(host string) string {
	if ipv4.MatchString(host) {
		return host
	}
	return ""
}

// backend returns the address the site proxies to, like 127.0.0.1:8081.
func (c *nginxConfig) backend() string {
	if len(c.proxies) == 0 {
		return ""
	}
	u, err := url.Parse(c.proxies[len(c.proxies)-1])
	if err != nil {
		return ""
	}
	if servers := c.upstreams[u.Hostname()]; len(servers) > 0 {
		return servers[0]
	}
	port := u.Port()
	if port == "" {
		port = "80"
	}
	return u.Hostname() + ":" + port
}

// loadNginx makes nginx use the configuration on disk, as a reload does.
func (fs *fakeFs) loadNginx() string {
	config, msg := fs.checkNginx()
	if msg != "" {
		return msg
	}
	fs.backend = config.backend()
	return ""
}

func (fs *fakeFs) appendLog(path string, line string) {
	fs.writeFile(path, fs.files[path]+line)
}

func backendWorks(backend string) bool {
	host, port, ok := strings.Cut(backend, ":")
	return ok && port == strconv.Itoa(appPort) && (host == "127.0.0.1" || host == "localhost")
}

// logRequest serves a request through nginx and logs it, returning the status.
func (fs *fakeFs) logRequest(at time.Time, path string, client string) int {
	status := 200
	if !backendWorks(fs.backend) {
		status = 502
		fs.appendLog("/var/log/nginx/error.log", fmt.Sprintf("%s [error] 846#846: *%d connect() failed (111: Connection refused) while connecting to upstream, client: %s, server: shop.example.com, request: \"GET %s HTTP/1.1\", upstream: \"http://%s%s\", host: \"shop.example.com\"\n",
			at.Format("2006/01/02 15:04:05"), 1000+len(fs.files["/var/log/nginx/access.log"])%9000, client, path, fs.backend, path))
	}
	fs.appendLog("/var/log/nginx/access.log", fmt.Sprintf("%s - - [%s] \"GET %s HTTP/1.1\" %d %d \"-\" \"Mozilla/5.0\"\n",
		client, at.Format("02/Jan/2006:15:04:05 +0000"), path, status, map[bool]int{true: 157, false: 2318}[status == 502]))
	return status
}

func webCommand(s *fakeShell, args []string, stdin string) (string, string, int, bool) {
	fs := s.fs
	switch args[0] {
	case "nginx":
		return nginxCommand(s, args[1:])
	case "systemctl", "service":
		unitArgs := args[1:]
		if args[0] == "service" && len(unitArgs) >= 2 {
			unitArgs = []string{unitArgs[1], unitArgs[0]}
		}
		return systemctl(s, unitArgs)
	case "journalctl":
		unit := ""
		for i, arg := range args {
			if (arg == "-u" || arg == "--unit") && i+1 < len(args) {
				unit = strings.TrimSuffix(args[i+1], ".service")
			} else if strings.HasPrefix(arg, "-u") && len(arg) > 2 {
				unit = strings.TrimSuffix(arg[2:], ".service")
			}
		}
		switch unit {
		case "shop":
			return "Dec 08 10:02:11 shop-web-01 systemd[1]: Started shop.service - Shop app (gunicorn).\n" +
				"Dec 08 10:02:12 shop-web-01 gunicorn[901]: [INFO] Starting gunicorn 23.0.0\n" +
				"Dec 08 10:02:12 shop-web-01 gunicorn[901]: [INFO] Listening at: http://127.0.0.1:8080 (901)\n" +
				"Dec 08 10:02:12 shop-web-01 gunicorn[901]: [INFO] Booting worker with pid: 903\n", "", 0, true
		case "nginx":
			return "Nov 27 08:00:03 shop-web-01 systemd[1]: Starting nginx.service - A high performance web server and a reverse proxy server...\n" +
				"Nov 27 08:00:03 shop-web-01 systemd[1]: Started nginx.service - A high performance web server and a reverse proxy server.\n", "", 0, true
		}
		return "-- No entries --\n", "", 0, true
	case "ss", "netstat":
		var sb strings.Builder
		sb.WriteString("State  Recv-Q Send-Q Local Address:Port  Peer Address:Port Process\n")
		listen := func(addr string, process string) {
			if !s.root {
				process = ""
			}
			sb.WriteString(fmt.Sprintf("LISTEN 0      511    %-19s 0.0.0.0:*         %s\n", addr, process))
		}
		listen("0.0.0.0:22", `users:(("sshd",pid=612,fd=3))`)
		if fs.nginxRunning {
			listen("0.0.0.0:80", `users:(("nginx",pid=847,fd=6),("nginx",pid=846,fd=6),("nginx",pid=845,fd=6))`)
		}
		listen("127.0.0.1:8080", `users:(("gunicorn",pid=903,fd=5),("gunicorn",pid=901,fd=5))`)
		listen("127.0.0.1:9100", `users:(("node_exporter",pid=930,fd=3))`)
		return sb.String(), "", 0, true
	case "curl":
		return curl(s, args[1:])
	}
	return "", "", 0, false
}

func nginxCommand(s *fakeShell, args []string) (string, string, int, bool) {
	fs := s.fs
	test := false
	dump := false
	signal := ""
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "-t", "-q":
			test = test || args[i] == "-t"
		case "-T":
			test, dump = true, true
		case "-s":
			if i+1 < len(args) {
				signal = args[i+1]
				i++
			}
		case "-v", "-V":
			return "", "nginx version: nginx/1.24.0 (Ubuntu)\n", 0, true
		case "-c", "-g", "-p":
			i++
		}
	}
	if !s.root && (test || signal != "") {
		return "", "nginx: [alert] could not open error log file: open() \"/var/log/nginx/error.log\" failed (13: Permission denied)\n" +
			"nginx: [emerg] open() \"/run/nginx.pid\" failed (13: Permission denied)\n" +
			"nginx: configuration file /etc/nginx/nginx.conf test failed\n", 1, true
	}
	if test {
		if _, msg := fs.checkNginx(); msg != "" {
			return "", "nginx: [emerg] " + msg + "\nnginx: configuration file /etc/nginx/nginx.conf test failed\n", 1, true
		}
		out := ""
		if dump {
			for _, file := range fs.nginxFiles() {
				out += "# configuration file " + file.path + ":\n" + file.content + "\n"
			}
		}
		return out, "nginx: the configuration file /etc/nginx/nginx.conf syntax is ok\nnginx: configuration file /etc/nginx/nginx.conf test is successful\n", 0, true
	}
	switch signal {
	case "reload":
		if !fs.nginxRunning {
			return "", "nginx: [error] invalid PID number \"\" in \"/run/nginx.pid\"\n", 1, true
		}
		if msg := fs.loadNginx(); msg != "" {
			return "", "nginx: [emerg] " + msg + "\n", 1, true
		}
		fs.appendLog("/var/log/nginx/error.log", time.Now().UTC().Format("2006/01/02 15:04:05")+" [notice] 4230#4230: signal process started\n")
		return "", "", 0, true
	case "stop", "quit":
		fs.nginxRunning = false
		return "", "", 0, true
	case "":
		if !s.root {
			return "", "nginx: [emerg] bind() to 0.0.0.0:80 failed (13: Permission denied)\n", 1, true
		}
		if fs.nginxRunning {
			return "", "nginx: [emerg] bind() to 0.0.0.0:80 failed (98: Address already in use)\n", 1, true
		}
		if msg := fs.loadNginx(); msg != "" {
			return "", "nginx: [emerg] " + msg + "\n", 1, true
		}
		fs.nginxRunning = true
		return "", "", 0, true
	}
	return "", fmt.Sprintf("nginx: invalid option: \"%s\"\n", signal), 1, true
}

func systemctl(s *fakeShell, args []string) (string, string, int, bool) {
	fs := s.fs
	verb := ""
	units := []string{}
	for _, arg := range args {
		if strings.HasPrefix(arg, "-") {
			continue
		}
		if verb == "" {
			verb = arg
		} else {
			units = append(units, strings.TrimSuffix(arg, ".service"))
		}
	}
	if verb == "" {
		return "", "systemctl: a command is required\n", 1, true
	}
	if len(units) == 0 {
		units = []string{""}
	}
	unit := units[0]

	switch verb {
	case "status", "is-active":
		active := "active (running)"
		since := "Thu 2026-11-27 08:00:03 UTC; 12 days ago"
		switch unit {
		case "nginx":
			if !fs.nginxRunning {
				active = "inactive (dead)"
			}
		case "shop":
			since = "Tue 2026-12-08 10:02:11 UTC; 1 day ago"
		case "ssh", "sshd":
		default:
			return "", fmt.Sprintf("Unit %s.service could not be found.\n", unit), 4, true
		}
		if verb == "is-active" {
			if strings.HasPrefix(active, "active") {
				return "active\n", "", 0, true
			}
			return "inactive\n", "", 3, true
		}
		var sb strings.Builder
		switch unit {
		case "nginx":
			sb.WriteString("● nginx.service - A high performance web server and a reverse proxy server\n")
			sb.WriteString("     Loaded: loaded (/usr/lib/systemd/system/nginx.service; enabled; preset: enabled)\n")
			sb.WriteString("     Active: " + active + " since " + since + "\n")
			if fs.nginxRunning {
				sb.WriteString("   Main PID: 845 (nginx)\n      Tasks: 3 (limit: 4558)\n     Memory: 6.2M\n")
				sb.WriteString("     CGroup: /system.slice/nginx.service\n             ├─845 \"nginx: master process /usr/sbin/nginx -g daemon on; master_process on;\"\n             ├─846 \"nginx: worker process\"\n             └─847 \"nginx: worker process\"\n")
			}
		case "shop":
			sb.WriteString("● shop.service - Shop app (gunicorn)\n")
			sb.WriteString("     Loaded: loaded (/etc/systemd/system/shop.service; enabled; preset: enabled)\n")
			sb.WriteString("     Active: " + active + " since " + since + "\n")
			sb.WriteString("   Main PID: 901 (gunicorn)\n     CGroup: /system.slice/shop.service\n             ├─901 /srv/shop/venv/bin/python3 /srv/shop/venv/bin/gunicorn --workers 3 --bind 127.0.0.1:8080 shop.wsgi\n             └─903 /srv/shop/venv/bin/python3 /srv/shop/venv/bin/gunicorn --workers 3 --bind 127.0.0.1:8080 shop.wsgi\n")
			sb.WriteString("\nDec 08 10:02:12 shop-web-01 gunicorn[901]: [INFO] Listening at: http://127.0.0.1:8080 (901)\n")
		default:
			sb.WriteString("● ssh.service - OpenBSD Secure Shell server\n     Active: " + active + " since " + since + "\n")
		}
		return sb.String(), "", 0, true
	case "reload", "restart", "start", "stop", "reload-or-restart", "try-reload-or-restart":
		if !s.root {
			return "", fmt.Sprintf("Failed to %s %s.service: Interactive authentication required.\nSee system logs and 'systemctl status %s.service' for details.\n", verb, unit, unit), 1, true
		}
		switch unit {
		case "nginx":
			if verb == "stop" {
				fs.nginxRunning = false
				return "", "", 0, true
			}
			if verb == "reload" && !fs.nginxRunning {
				return "", "nginx.service is not active, cannot reload.\n", 1, true
			}
			if msg := fs.loadNginx(); msg != "" {
				return "", "Job for nginx.service failed because the control process exited with error code.\nSee \"systemctl status nginx.service\" and \"journalctl -xeu nginx.service\" for details.\n", 1, true
			}
			fs.nginxRunning = true
			return "", "", 0, true
		case "shop", "ssh", "sshd":
			return "", "", 0, true
		}
		return "", fmt.Sprintf("Failed to %s %s.service: Unit %s.service not found.\n", verb, unit, unit), 5, true
	case "daemon-reload", "enable", "disable", "list-units", "cat":
		if verb == "cat" && unit == "shop" {
			return "# /etc/systemd/system/shop.service\n" + fs.files["/etc/systemd/system/shop.service"], "", 0, true
		}
		return "", "", 0, true
	}
	return "", fmt.Sprintf("Unknown command verb '%s'.\n", verb), 1, true
}

const badGatewayPage = `<html>
<head><title>502 Bad Gateway</title></head>
<body>
<center><h1>502 Bad Gateway</h1></center>
<hr><center>nginx</center>
</body>
</html>
`

const shopPage = `<!doctype html>
<html lang="en">
<head><meta charset="utf-8"><title>Shop</title><link rel="stylesheet" href="/static/site.css"></head>
<body><h1>Shop</h1><p>Free shipping on orders over $50.</p></body>
</html>
`

func curl(s *fakeShell, args []string) (string, string, int, bool) {
	fs := s.fs
	head, include, fail, verbose := false, false, false, false
	output, format := "", ""
	target := ""
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "-o" || arg == "--output":
			if i+1 < len(args) {
				output = args[i+1]
				i++
			}
		case arg == "-w" || arg == "--write-out":
			if i+1 < len(args) {
				format = args[i+1]
				i++
			}
		case arg == "-H" || arg == "-X" || arg == "-d" || arg == "-A" || arg == "-m" || arg == "-u" || arg == "--max-time" || arg == "--connect-timeout" || arg == "--header" || arg == "--request" || arg == "--data" || arg == "--user-agent" || arg == "--resolve":
			i++
		case arg == "-I" || arg == "--head":
			head = true
		case arg == "-i" || arg == "--include":
			include = true
		case arg == "-f" || arg == "--fail":
			fail = true
		case arg == "-v" || arg == "--verbose":
			verbose = true
		case strings.HasPrefix(arg, "--"):
		case strings.HasPrefix(arg, "-"):
			flags := arg[1:]
			head = head || strings.Contains(flags, "I")
			include = include || strings.Contains(flags, "i")
			fail = fail || strings.Contains(flags, "f")
			verbose = verbose || strings.Contains(flags, "v")
			if strings.HasSuffix(flags, "o") || strings.HasSuffix(flags, "w") {
				if i+1 < len(args) {
					if strings.HasSuffix(flags, "o") {
						output = args[i+1]
					} else {
						format = args[i+1]
					}
					i++
				}
			}
		default:
			target = arg
		}
	}
	if target == "" {
		return "", "curl: try 'curl --help' or 'curl --manual' for more information\n", 2, true
	}
	if !strings.Contains(target, "://") {
		target = "http://" + target
	}
	u, err := url.Parse(target)
	if err != nil || u.Hostname() == "" {
		return "", "curl: (3) URL rejected: Malformed input to a URL function\n", 3, true
	}
	host := u.Hostname()
	port := u.Port()
	if port == "" {
		port = "80"
		if u.Scheme == "https" {
			port = "443"
		}
	}
	path := u.RequestURI()

	if host != "localhost" && host != "127.0.0.1" && host != "shop.example.com" && host != webHostname && host != "::1" {
		return "", fmt.Sprintf("curl: (6) Could not resolve host: %s\n", host), 6, true
	}
	refused := func() (string, string, int, bool) {
		return "", fmt.Sprintf("curl: (7) Failed to connect to %s port %s after 0 ms: Couldn't connect to server\n", host, port), 7, true
	}

	status := 0
	body := ""
	server := "nginx"
	switch port {
	case "80":
		if !fs.nginxRunning {
			return refused()
		}
		if strings.HasPrefix(path, "/static/") {
			if content, ok := fs.files["/var/www/shop"+path]; ok {
				status, body = 200, content
			} else {
				status, body = 404, "<html><head><title>404 Not Found</title></head><body><center><h1>404 Not Found</h1></center><hr><center>nginx</center></body></html>\n"
			}
		} else {
			status = fs.logRequest(time.Now().UTC(), path, "127.0.0.1")
			body = shopPage
			if status == 502 {
				body = badGatewayPage
			}
		}
	case "8080":
		if host != "localhost" && host != "127.0.0.1" {
			return refused()
		}
		server = "gunicorn"
		status, body = 200, shopPage
	case "9100":
		server = ""
		status, body = 200, "# HELP node_load1 1m load average.\n# TYPE node_load1 gauge\nnode_load1 0.08\n"
	default:
		return refused()
	}

	reason := map[int]string{200: "OK", 404: "Not Found", 502: "Bad Gateway"}[status]
	headers := fmt.Sprintf("HTTP/1.1 %d %s\n", status, reason)
	if server != "" {
		headers += "Server: " + server + "\n"
	}
	headers += fmt.Sprintf("Date: %s\nContent-Type: text/html; charset=utf-8\nContent-Length: %d\nConnection: keep-alive\n\n", time.Now().UTC().Format(time.RFC1123), len(body))

	stderr := ""
	if verbose {
		stderr = fmt.Sprintf("*   Trying %s:%s...\n* Connected to %s (%s) port %s\n> GET %s HTTP/1.1\n> Host: %s\n> User-Agent: curl/8.5.0\n> Accept: */*\n>\n", host, port, host, host, port, path, u.Host)
		for _, line := range splitLines(headers) {
			stderr += "< " + line + "\n"
		}
	}
	if fail && status >= 400 {
		return "", stderr + fmt.Sprintf("curl: (22) The requested URL returned error: %d\n", status), 22, true
	}

	stdout := ""
	switch {
	case head:
		stdout = headers
	case include:
		stdout = headers + body
	default:
		stdout = body
	}
	if output != "" {
		if output != "/dev/null" {
			fs.writeFile(s.resolve(output), stdout)
		}
		stdout = ""
	}
	if format != "" {
		stdout += strings.NewReplacer("%{http_code}", strconv.Itoa(status), "%{response_code}", strconv.Itoa(status), `\n`, "\n").Replace(format)
	}
	return stdout, stderr, 0, true
}
