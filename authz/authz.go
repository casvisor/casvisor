// Copyright 2024 The Casbin Authors. All Rights Reserved.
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

package authz

import (
	"strings"

	"github.com/casbin/casbin/v2"
	"github.com/casbin/casbin/v2/model"
	"github.com/casdoor/casdoor-go-sdk/casdoorsdk"
	xormadapter "github.com/casdoor/xorm-adapter/v3"
	"github.com/casvisor/casvisor/conf"
	"github.com/casvisor/casvisor/object"
	stringadapter "github.com/qiangmzsx/string-adapter/v2"
)

var Enforcer *casbin.Enforcer

var userApis = map[string]bool{
	"/api/signin":                  true,
	"/api/signout":                 true,
	"/api/get-account":             true,
	"/api/get-login-review-status": true,
	"/api/cancel-login-review":     true,
	"/api/change-password":         true,
	"/api/get-mfa-setup":           true,
	"/api/enable-mfa":              true,
	"/api/disable-mfa":             true,
	"/api/get-assets":              true,
	"/api/get-asset":               true,
	"/api/get-asset-nodes":         true,
	"/api/add-asset-tunnel":        true,
	"/api/add-client-token":        true,
	"/api/get-database-tokens":     true,
	"/api/revoke-database-token":   true,
	"/api/get-asset-ssh":           true,
	"/api/get-asset-vnc":           true,
	"/api/get-asset-rdp":           true,
	"/api/get-asset-desktop":       true,
	"/api/get-asset-telnet":        true,
	"/api/start-session":           true,

	"/api/add-session-share":    true,
	"/api/get-session-shares":   true,
	"/api/revoke-session-share": true,
	"/api/get-session-share":    true,
	"/api/join-session-share":   true,

	"/api/get-asset-database":       true,
	"/api/export-database-result":   true,
	"/api/get-kubernetes-pods":      true,
	"/api/get-asset-kubernetes":     true,
	"/api/get-web-asset-url":        true,
	"/api/get-remote-browser":       true,
	"/api/get-asset-browser":        true,
	"/api/get-browser-download":     true,
	"/api/get-kubernetes-logs":      true,
	"/api/download-kubernetes-file": true,
	"/api/upload-kubernetes-file":   true,
	"/api/add-kubernetes-token":     true,
	"/api/get-kubernetes-tokens":    true,
	"/api/revoke-kubernetes-token":  true,
	"/api/get-agent-tokens":         true,
	"/api/add-agent-token":          true,
	"/api/revoke-agent-token":       true,
	"/api/get-agent-reviews":        true,
	"/api/review-agent-command":     true,

	"/api/get-session-files":     true,
	"/api/download-session-file": true,
	"/api/upload-session-file":   true,
	"/api/create-session-dir":    true,
	"/api/rename-session-file":   true,
	"/api/delete-session-file":   true,

	"/api/get-ssh-keys":    true,
	"/api/add-ssh-key":     true,
	"/api/delete-ssh-key":  true,
	"/api/get-ssh-gateway": true,

	"/api/get-access-requests":    true,
	"/api/get-requestable-assets": true,
	"/api/add-access-request":     true,
	"/api/cancel-access-request":  true,
}

func InitAuthz() {
	var err error

	tableNamePrefix := conf.GetConfigString("tableNamePrefix")
	driverName := conf.GetConfigString("driverName")
	dataSourceName := conf.GetConfigDataSourceName()
	if conf.GetConfigString("driverName") == "mysql" {
		dataSourceName = dataSourceName + conf.GetConfigString("dbName")
	}
	if object.IsSqlite(driverName) {
		driverName = "sqlite"
		dataSourceName = object.GetSqliteDataSourceName(dataSourceName)
	}

	a, err := xormadapter.NewAdapterWithTableName(driverName, dataSourceName, "api_rule", tableNamePrefix, true)
	if err != nil {
		panic(err)
	}

	modelText := `
[request_definition]
r = subOwner, subName, method, urlPath, objOwner, objName

[policy_definition]
p = subOwner, subName, method, urlPath, objOwner, objName

[role_definition]
g = _, _

[policy_effect]
e = some(where (p.eft == allow))

[matchers]
m = (r.subOwner == p.subOwner || p.subOwner == "*") && (r.subName == p.subName || p.subName == "*") && \
  (r.method == p.method || p.method == "*") && (r.urlPath == p.urlPath || p.urlPath == "*") && \
  (r.objOwner == p.objOwner || p.objOwner == "*") && (r.objName == p.objName || p.objName == "*")
`

	m, err := model.NewModelFromString(modelText)
	if err != nil {
		panic(err)
	}

	Enforcer, err = casbin.NewEnforcer(m, a)
	if err != nil {
		panic(err)
	}

	if true {
		ruleText := `
p, built-in, *, *, *, *, *
p, app, *, *, *, *, *
p, *, *, POST, /api/signin, *, *
p, *, *, POST, /api/signout, *, *
p, *, *, GET, /api/get-account, *, *
p, *, *, GET, /api/connect-agent, *, *
p, *, *, GET, /api/get-login-review-status, *, *
p, *, *, POST, /api/cancel-login-review, *, *
`

		sa := stringadapter.NewAdapter(ruleText)
		// load all rules from string adapter to enforcer's memory
		err := sa.LoadPolicy(Enforcer.GetModel())
		if err != nil {
			panic(err)
		}

		// save all rules from enforcer's memory to Xorm adapter (DB)
		// same as:
		// a.SavePolicy(Enforcer.GetModel())
		err = Enforcer.SavePolicy()
		if err != nil {
			panic(err)
		}
	}
}

func IsAllowed(user *casdoorsdk.User, subOwner string, subName string, method string, urlPath string, objOwner string, objName string) bool {
	if conf.GetConfigBool("isDemoMode") {
		if !isAllowedInDemoMode(method, urlPath) {
			return false
		}
	}

	if user == nil && subOwner == "app" {
		return true
	}

	if user != nil {
		if user.IsDeleted {
			return false
		}

		if user.Owner == "built-in" {
			return true
		}

		if objOwner != "" && objOwner != user.Owner {
			return false
		}

		if object.IsAdminUser(user) {
			return true
		}

		return userApis[urlPath]
	}

	res, err := Enforcer.Enforce(subOwner, subName, method, urlPath, objOwner, objName)
	if err != nil {
		panic(err)
	}

	return res
}

func isAllowedInDemoMode(method string, urlPath string) bool {
	if method == "POST" {
		if strings.HasPrefix(urlPath, "/api/signin") || urlPath == "/api/signout" || urlPath == "/api/add-asset-tunnel" || urlPath == "/api/start-session" || urlPath == "/api/stop-session" ||
			urlPath == "/api/add-agent-token" || urlPath == "/api/revoke-agent-token" || urlPath == "/api/review-agent-command" {
			return true
		} else {
			return false
		}
	}

	// If method equals GET
	return true
}
