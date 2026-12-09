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

package mcpserver

import (
	"encoding/json"
	"fmt"

	"github.com/casvisor/casvisor/object"
)

type tool struct {
	Name        string                 `json:"name"`
	Title       string                 `json:"title"`
	Description string                 `json:"description"`
	InputSchema map[string]interface{} `json:"inputSchema"`
	Annotations map[string]interface{} `json:"annotations"`
}

func stringProperty(description string) map[string]interface{} {
	return map[string]interface{}{"type": "string", "description": description}
}

func integerProperty(description string) map[string]interface{} {
	return map[string]interface{}{"type": "integer", "description": description}
}

var (
	assetProperty   = stringProperty("The name of the asset, as list_assets gives it")
	accountProperty = stringProperty("The system account to act as, one of the accounts list_assets gives; the asset's own account when left out")
)

var tools = []tool{
	{
		Name:        "list_assets",
		Title:       "List assets",
		Description: "List the SSH servers you may reach through Casvisor, with their names, systems and the accounts you may act as.",
		InputSchema: map[string]interface{}{"type": "object", "properties": map[string]interface{}{}},
		Annotations: map[string]interface{}{"readOnlyHint": true, "openWorldHint": false},
	},
	{
		Name:  "exec",
		Title: "Run a command",
		Description: "Run a shell command on an asset and return its exit code and output. It runs with sh -c on Linux and Unix, and in the default shell on Windows. " +
			"The rules of the administrators may block the command or hold it for approval.",
		InputSchema: map[string]interface{}{
			"type": "object",
			"properties": map[string]interface{}{
				"asset":   assetProperty,
				"command": stringProperty("The command to run"),
				"account": accountProperty,
				"timeout": integerProperty("Seconds before the command is stopped, 120 by default and 1800 at most"),
			},
			"required": []string{"asset", "command"},
		},
		Annotations: map[string]interface{}{"readOnlyHint": false, "destructiveHint": true, "openWorldHint": false},
	},
	{
		Name:        "read_file",
		Title:       "Read a file",
		Description: "Read a text file on an asset, 256 KB at a time from an offset.",
		InputSchema: map[string]interface{}{
			"type": "object",
			"properties": map[string]interface{}{
				"asset":   assetProperty,
				"path":    stringProperty("The absolute path of the file"),
				"account": accountProperty,
				"offset":  integerProperty("The byte to start reading from, 0 by default"),
				"limit":   integerProperty("How many bytes to read, 262144 by default and 1048576 at most"),
			},
			"required": []string{"asset", "path"},
		},
		Annotations: map[string]interface{}{"readOnlyHint": true, "openWorldHint": false},
	},
	{
		Name:  "write_file",
		Title: "Write a file",
		Description: "Write the whole content of a text file on an asset, creating it if it does not exist. " +
			"Read the file first and send it back in full with your change. The administrators see the change as a diff and may hold it for approval.",
		InputSchema: map[string]interface{}{
			"type": "object",
			"properties": map[string]interface{}{
				"asset":   assetProperty,
				"path":    stringProperty("The absolute path of the file"),
				"content": stringProperty("The new content of the whole file, 1 MB at most"),
				"account": accountProperty,
			},
			"required": []string{"asset", "path", "content"},
		},
		Annotations: map[string]interface{}{"readOnlyHint": false, "destructiveHint": true, "idempotentHint": true, "openWorldHint": false},
	},
}

type toolArguments struct {
	Asset   string `json:"asset"`
	Account string `json:"account"`
	Command string `json:"command"`
	Timeout int    `json:"timeout"`
	Path    string `json:"path"`
	Offset  int64  `json:"offset"`
	Limit   int    `json:"limit"`
	Content string `json:"content"`
}

// callTool runs the tool, nil meaning that there is no such tool.
func callTool(caller *object.AgentCaller, name string, arguments json.RawMessage) (*object.AgentResult, error) {
	var args toolArguments
	if len(arguments) != 0 && string(arguments) != "null" {
		err := json.Unmarshal(arguments, &args)
		if err != nil {
			return &object.AgentResult{Text: fmt.Sprintf("Invalid arguments: %s", err.Error()), IsError: true}, nil
		}
	}

	switch name {
	case "list_assets":
		return caller.ListAssets()
	case "exec":
		return caller.Exec(args.Asset, args.Account, args.Command, args.Timeout)
	case "read_file":
		return caller.ReadFile(args.Asset, args.Account, args.Path, args.Offset, args.Limit)
	case "write_file":
		return caller.WriteFile(args.Asset, args.Account, args.Path, args.Content)
	}
	return nil, nil
}
