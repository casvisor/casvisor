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
	"bytes"
	"io"
	"os"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/pkg/sftp"
)

const (
	maxFileSize  = 256 * 1024
	maxFileCount = 500
)

// fakeFs is the in-memory file system of one SSH connection, shared by its shells, commands
// and SFTP, and thrown away when the connection closes.
type fakeFs struct {
	mu      sync.Mutex
	profile *profile
	files   map[string]string
	dirs    map[string]bool
	started time.Time

	// the web server's state: whether nginx runs, and where the configuration it loaded proxies to
	nginxRunning bool
	backend      string
}

func newFakeFs(p *profile) *fakeFs {
	fs := &fakeFs{
		profile: p,
		files:   map[string]string{},
		dirs:    map[string]bool{"/": true},
		started: time.Now(),
	}
	for _, dir := range []string{"/tmp", p.home} {
		fs.mkdirAll(dir)
	}
	for path, content := range p.files {
		fs.writeFile(path, content)
	}
	if p.init != nil {
		p.init(fs)
	}
	return fs
}

func parentDir(path string) string {
	index := strings.LastIndex(path, "/")
	if index <= 0 {
		return "/"
	}
	return path[:index]
}

func baseName(path string) string {
	if path == "/" {
		return "/"
	}
	return path[strings.LastIndex(path, "/")+1:]
}

func (fs *fakeFs) isFull() bool {
	return len(fs.dirs)+len(fs.files) >= maxFileCount
}

func (fs *fakeFs) mkdirAll(path string) bool {
	for p := path; p != "/"; p = parentDir(p) {
		if _, ok := fs.files[p]; ok {
			return false
		}
	}
	for p := path; p != "/"; p = parentDir(p) {
		if !fs.dirs[p] {
			if fs.isFull() {
				return false
			}
			fs.dirs[p] = true
		}
	}
	return true
}

func (fs *fakeFs) writeFile(path string, content string) bool {
	if fs.dirs[path] {
		return false
	}
	if _, ok := fs.files[path]; !ok && fs.isFull() {
		return false
	}
	if len(content) > maxFileSize {
		content = content[:maxFileSize]
	}
	if !fs.mkdirAll(parentDir(path)) {
		return false
	}
	fs.files[path] = content
	return true
}

func (fs *fakeFs) exists(path string) bool {
	_, ok := fs.files[path]
	return ok || fs.dirs[path]
}

// list returns the names in a directory, the directories ending with a slash.
func (fs *fakeFs) list(dir string) []string {
	names := []string{}
	prefix := strings.TrimSuffix(dir, "/") + "/"
	for path := range fs.dirs {
		if path != "/" && parentDir(path) == dir {
			names = append(names, strings.TrimPrefix(path, prefix)+"/")
		}
	}
	for path := range fs.files {
		if parentDir(path) == dir {
			names = append(names, strings.TrimPrefix(path, prefix))
		}
	}
	sort.Strings(names)
	return names
}

// removeAll removes a file or a directory with everything in it.
func (fs *fakeFs) removeAll(path string) {
	delete(fs.files, path)
	delete(fs.dirs, path)
	prefix := path + "/"
	for p := range fs.files {
		if strings.HasPrefix(p, prefix) {
			delete(fs.files, p)
		}
	}
	for p := range fs.dirs {
		if strings.HasPrefix(p, prefix) {
			delete(fs.dirs, p)
		}
	}
}

func (fs *fakeFs) stat(path string) (os.FileInfo, error) {
	if content, ok := fs.files[path]; ok {
		return &fileInfo{name: baseName(path), size: int64(len(content)), modTime: fs.started}, nil
	}
	if fs.dirs[path] {
		return &fileInfo{name: baseName(path), dir: true, modTime: fs.started}, nil
	}
	return nil, os.ErrNotExist
}

type fileInfo struct {
	name    string
	size    int64
	dir     bool
	modTime time.Time
}

func (fi *fileInfo) Name() string       { return fi.name }
func (fi *fileInfo) Size() int64        { return fi.size }
func (fi *fileInfo) ModTime() time.Time { return fi.modTime }
func (fi *fileInfo) IsDir() bool        { return fi.dir }
func (fi *fileInfo) Sys() interface{}   { return nil }
func (fi *fileInfo) Mode() os.FileMode {
	if fi.dir {
		return os.ModeDir | 0o755
	}
	return 0o644
}

// The SFTP side of the file system, for the file panel and the file tools of AI agents.

func cleanSftpPath(path string) string {
	return (&fakeShell{cwd: "/"}).resolve(path)
}

func (fs *fakeFs) Fileread(r *sftp.Request) (io.ReaderAt, error) {
	fs.mu.Lock()
	defer fs.mu.Unlock()
	path := cleanSftpPath(r.Filepath)
	content, ok := fs.files[path]
	if !ok {
		if fs.dirs[path] {
			return nil, sftp.ErrSSHFxFailure
		}
		return nil, os.ErrNotExist
	}
	return bytes.NewReader([]byte(content)), nil
}

type fileWriter struct {
	fs   *fakeFs
	path string
}

func (w *fileWriter) WriteAt(p []byte, offset int64) (int, error) {
	w.fs.mu.Lock()
	defer w.fs.mu.Unlock()
	if offset+int64(len(p)) > maxFileSize {
		return 0, sftp.ErrSSHFxFailure
	}
	content := []byte(w.fs.files[w.path])
	if end := int(offset) + len(p); end > len(content) {
		content = append(content, make([]byte, end-len(content))...)
	}
	copy(content[offset:], p)
	if !w.fs.writeFile(w.path, string(content)) {
		return 0, sftp.ErrSSHFxFailure
	}
	return len(p), nil
}

func (fs *fakeFs) Filewrite(r *sftp.Request) (io.WriterAt, error) {
	fs.mu.Lock()
	defer fs.mu.Unlock()
	path := cleanSftpPath(r.Filepath)
	if fs.dirs[path] || !fs.dirs[parentDir(path)] {
		return nil, os.ErrNotExist
	}
	if !fs.profile.canWrite(path) {
		return nil, os.ErrPermission
	}
	content, ok := fs.files[path]
	if !ok || r.Pflags().Trunc {
		content = ""
	}
	if !fs.writeFile(path, content) {
		return nil, sftp.ErrSSHFxFailure
	}
	return &fileWriter{fs: fs, path: path}, nil
}

func (fs *fakeFs) Filecmd(r *sftp.Request) error {
	fs.mu.Lock()
	defer fs.mu.Unlock()
	path := cleanSftpPath(r.Filepath)
	switch r.Method {
	case "Setstat":
		return nil
	case "Mkdir":
		if fs.exists(path) || !fs.dirs[parentDir(path)] {
			return sftp.ErrSSHFxFailure
		}
		if !fs.profile.canWrite(path) {
			return os.ErrPermission
		}
		fs.dirs[path] = true
	case "Remove":
		if _, ok := fs.files[path]; !ok {
			return os.ErrNotExist
		}
		if !fs.profile.canWrite(path) {
			return os.ErrPermission
		}
		delete(fs.files, path)
	case "Rmdir":
		if !fs.dirs[path] || len(fs.list(path)) > 0 {
			return sftp.ErrSSHFxFailure
		}
		if !fs.profile.canWrite(path) {
			return os.ErrPermission
		}
		delete(fs.dirs, path)
	case "Rename":
		target := cleanSftpPath(r.Target)
		content, ok := fs.files[path]
		if !ok || fs.dirs[target] || !fs.dirs[parentDir(target)] {
			return sftp.ErrSSHFxFailure
		}
		if !fs.profile.canWrite(path) || !fs.profile.canWrite(target) {
			return os.ErrPermission
		}
		delete(fs.files, path)
		fs.files[target] = content
	default:
		return sftp.ErrSSHFxOpUnsupported
	}
	return nil
}

type listerAt []os.FileInfo

func (l listerAt) ListAt(out []os.FileInfo, offset int64) (int, error) {
	if offset >= int64(len(l)) {
		return 0, io.EOF
	}
	n := copy(out, l[offset:])
	if n < len(out) {
		return n, io.EOF
	}
	return n, nil
}

func (fs *fakeFs) Filelist(r *sftp.Request) (sftp.ListerAt, error) {
	fs.mu.Lock()
	defer fs.mu.Unlock()
	path := cleanSftpPath(r.Filepath)
	switch r.Method {
	case "List":
		if !fs.dirs[path] {
			return nil, os.ErrNotExist
		}
		res := listerAt{}
		for _, name := range fs.list(path) {
			info, err := fs.stat(strings.TrimSuffix(path, "/") + "/" + strings.TrimSuffix(name, "/"))
			if err == nil {
				res = append(res, info)
			}
		}
		return res, nil
	case "Stat":
		info, err := fs.stat(path)
		if err != nil {
			return nil, err
		}
		return listerAt{info}, nil
	}
	return nil, sftp.ErrSSHFxOpUnsupported
}
