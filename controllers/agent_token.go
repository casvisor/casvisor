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

package controllers

import (
	"encoding/json"
	"fmt"

	"github.com/casvisor/casvisor/conf"
	"github.com/casvisor/casvisor/object"
)

// demoAgentTokenHours is how long an agent token lasts at most in demo mode.
const demoAgentTokenHours = 24

type AgentTokenRequest struct {
	DisplayName string   `json:"displayName"`
	Assets      []string `json:"assets"`
	ReadOnly    bool     `json:"readOnly"`
	Hours       int      `json:"hours"`
}

// NewAgentToken is an agent token just issued, with the token itself, shown once.
type NewAgentToken struct {
	Name       string `json:"name"`
	Token      string `json:"token"`
	ExpireTime string `json:"expireTime"`
}

// GetAgentTokens
// @Title GetAgentTokens
// @Tag Agent Token API
// @Description list the agent tokens that are still valid: the user's own, and those of the whole organization for administrators
// @Success 200 {array} object.AgentToken The Response object
// @router /get-agent-tokens [get]
func (c *ApiController) GetAgentTokens() {
	user := c.GetSessionUser()
	if user == nil {
		c.ResponseError("please sign in first")
		return
	}

	userId := getUserId(user)
	if object.IsAdminUser(user) {
		userId = ""
	}
	tokens, err := object.GetAgentTokens(user.Owner, userId)
	if err != nil {
		c.ResponseError(err.Error())
		return
	}

	c.ResponseOk(tokens)
}

// AddAgentToken
// @Title AddAgentToken
// @Tag Agent Token API
// @Description issue an agent token for the signed-in user, which an AI agent like Claude Code or Codex puts in the Authorization header to call the tools of the MCP server at /api/mcp; the agent reaches SSH assets with the user's permissions, and every command goes through the command rules
// @Param   body    body   controllers.AgentTokenRequest  true        "The display name, the assets it is limited to, whether it is read-only, and how many hours it lasts"
// @Success 200 {object} controllers.NewAgentToken The Response object
// @router /add-agent-token [post]
func (c *ApiController) AddAgentToken() {
	user := c.GetSessionUser()
	if user == nil {
		c.ResponseError("please sign in first")
		return
	}

	var req AgentTokenRequest
	err := json.Unmarshal(c.Ctx.Input.RequestBody, &req)
	if err != nil {
		c.ResponseError(err.Error())
		return
	}
	if conf.GetConfigBool("isDemoMode") && (req.Hours <= 0 || req.Hours > demoAgentTokenHours) {
		req.Hours = demoAgentTokenHours
	}

	token, value, err := object.AddAgentToken(&object.AgentToken{
		Owner:       user.Owner,
		DisplayName: req.DisplayName,
		User:        getUserId(user),
		Assets:      req.Assets,
		ReadOnly:    req.ReadOnly,
		ClientIp:    c.getClientIp(),
	}, req.Hours)
	if err != nil {
		c.ResponseError(err.Error())
		return
	}

	c.ResponseOk(NewAgentToken{Name: token.GetId(), Token: value, ExpireTime: token.ExpireTime})
}

// RevokeAgentToken
// @Title RevokeAgentToken
// @Tag Agent Token API
// @Description revoke an agent token, the user's own or, for administrators, any of the organization, and end the sessions of its agent
// @Param   id    query    string  true        "The id of the agent token"
// @Success 200 {object} controllers.Response The Response object
// @router /revoke-agent-token [post]
func (c *ApiController) RevokeAgentToken() {
	user := c.GetSessionUser()
	if user == nil {
		c.ResponseError("please sign in first")
		return
	}

	id := c.Input().Get("id")
	token, err := object.GetAgentToken(id)
	if err != nil {
		c.ResponseError(err.Error())
		return
	}
	if token == nil || token.Owner != user.Owner && user.Owner != "built-in" {
		c.ResponseError(fmt.Sprintf("the agent token: %s does not exist", id))
		return
	}
	if token.User != getUserId(user) && !object.IsAdminUser(user) {
		c.ResponseError("you can only revoke your own agent tokens")
		return
	}

	err = object.RevokeAgentToken(token, getUserId(user))
	if err != nil {
		c.ResponseError(err.Error())
		return
	}

	c.ResponseOk()
}
