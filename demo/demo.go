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
	"net"
	"slices"
	"strconv"

	"github.com/beego/beego/logs"
	"github.com/casvisor/casvisor/conf"
	"github.com/casvisor/casvisor/object"
	"github.com/casvisor/casvisor/util"
)

// StartDemoTargets runs the fake SSH and VNC servers that the demo site connects to,
// and creates their assets and a permission letting every signed-in user connect.
func StartDemoTargets() {
	if !conf.GetConfigBool("demoTargets") {
		return
	}

	sshAddress := getAddress("demoSshAddress", "127.0.0.1:19122")
	vncAddress := getAddress("demoVncAddress", "127.0.0.1:19159")

	err := startSshServer(sshAddress)
	if err != nil {
		panic(err)
	}
	err = startVncServer(vncAddress)
	if err != nil {
		panic(err)
	}

	owner := conf.GetConfigString("casdoorOrganization")
	err = addDemoData(owner, sshAddress, vncAddress)
	if err != nil {
		panic(err)
	}
	logs.Info("demo targets: SSH on %s, VNC on %s", sshAddress, vncAddress)
}

func getAddress(key string, defaultAddress string) string {
	address := conf.GetConfigString(key)
	if address == "" {
		return defaultAddress
	}
	return address
}

func addDemoData(owner string, sshAddress string, vncAddress string) error {
	sshHost, sshPort, err := splitAddress(sshAddress)
	if err != nil {
		return err
	}
	vncHost, vncPort, err := splitAddress(vncAddress)
	if err != nil {
		return err
	}

	assets := []*object.Asset{
		{
			Owner: owner, Name: "demo-ssh", DisplayName: "Demo Linux server (SSH)",
			Description: "A sandboxed shell with an in-memory file system",
			Tag:         "demo", Os: "Linux", Protocol: "SSH",
			Host: sshHost, Port: sshPort, Username: Username, Password: Password,
		},
		{
			Owner: owner, Name: "demo-web", DisplayName: "Demo web server (nginx answers 502)",
			Description: "A sandboxed web server for AI agents to fix: nginx proxies the shop to the wrong port",
			Tag:         "demo", Os: "Linux", Protocol: "SSH",
			Host: sshHost, Port: sshPort, Username: WebUsername, Password: Password,
		},
		{
			Owner: owner, Name: "demo-vnc", DisplayName: "Demo desktop (VNC)",
			Description: "A private desktop to type and draw on",
			Tag:         "demo", Os: "Linux", Protocol: "VNC",
			Host: vncHost, Port: vncPort, Password: Password,
		},
	}
	for _, asset := range assets {
		existing, err := object.GetAsset(asset.GetId())
		if err != nil {
			return err
		}
		if existing != nil {
			continue
		}

		asset.CreatedTime = util.GetCurrentTime()
		asset.UpdatedTime = asset.CreatedTime
		_, err = object.AddAsset(asset)
		if err != nil {
			return err
		}
	}

	actions := []string{object.ActionConnect, object.ActionCopy, object.ActionPaste, object.ActionUpload, object.ActionDownload}
	permission, err := object.GetPermission(owner + "/demo-everyone")
	if err != nil {
		return err
	}
	if permission == nil {
		_, err = object.AddPermission(&object.Permission{
			Owner: owner, Name: "demo-everyone", CreatedTime: util.GetCurrentTime(),
			DisplayName: "Everyone can use the demo assets",
			Users:       []string{"*"},
			AssetTags:   []string{"demo"},
			Actions:     actions,
			IsEnabled:   true,
		})
		if err != nil {
			return err
		}
	} else if !slices.Contains(permission.Actions, object.ActionUpload) {
		// the file tools of AI agents read and write files
		permission.Actions = actions
		_, err = object.UpdatePermission(permission.GetId(), permission)
		if err != nil {
			return err
		}
	}

	rules := []*object.CommandRule{
		{
			Owner: owner, Name: "demo-block-recursive-delete", DisplayName: "Block recursive deletes",
			Description: "rm -r and rm -rf are refused on the demo servers, for people and AI agents alike",
			Pattern:     `\brm\s+(\S+\s+)*(-[a-zA-Z]*[rR][a-zA-Z]*|--recursive)(\s|$)`,
			Action:      object.CommandActionBlock,
			AssetTags:   []string{"demo"},
			IsEnabled:   true,
		},
		{
			Owner: owner, Name: "demo-review-etc-changes", DisplayName: "Approve changes to /etc",
			Description: "Writing a file under /etc on the demo web server waits for approval; the user who issued an AI agent's token approves its changes on the Agent approvals page",
			Pattern:     `^sftp put /etc/|(\bsed\b.*\s-[a-zA-Z]*i|\btee\b|>|\bcp\b|\bmv\b|\binstall\b|\bln\b|\btruncate\b|\bchmod\b|\bchown\b).*\s/etc/`,
			Action:      object.CommandActionReview,
			Assets:      []string{"demo-web"},
			IsEnabled:   true,
		},
	}
	for _, rule := range rules {
		existing, err := object.GetCommandRule(rule.GetId())
		if err != nil {
			return err
		}
		if existing != nil {
			continue
		}
		rule.CreatedTime = util.GetCurrentTime()
		rule.UpdatedTime = rule.CreatedTime
		_, err = object.AddCommandRule(rule)
		if err != nil {
			return err
		}
	}
	return nil
}

func splitAddress(address string) (string, int, error) {
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return "", 0, err
	}
	portNumber, err := strconv.Atoi(port)
	return host, portNumber, err
}
