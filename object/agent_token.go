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

package object

import (
	"crypto/rand"
	"encoding/base32"
	"fmt"
	"strings"
	"time"

	"github.com/casvisor/casvisor/util"
	"xorm.io/core"
)

const agentTokenPrefix = "cva_"

const (
	AgentTokenDefaultHours = 24 * 30
	AgentTokenMaxHours     = 24 * 365
)

// AgentToken lets an AI agent, like Claude Code or Codex, reach assets through the MCP server
// of Casvisor on behalf of a user, with the user's permissions and the command rules. Only a
// hash of the token is kept.
type AgentToken struct {
	Owner       string `xorm:"varchar(100) notnull pk" json:"owner"`
	Name        string `xorm:"varchar(100) notnull pk" json:"name"`
	CreatedTime string `xorm:"varchar(100)" json:"createdTime"`

	DisplayName string `xorm:"varchar(100)" json:"displayName"`
	Hash        string `xorm:"varchar(100) index" json:"-"`
	User        string `xorm:"varchar(200) index" json:"user"`
	// Assets are the names of the assets the agent may reach, any the user may reach when empty
	Assets []string `xorm:"mediumtext" json:"assets"`
	// ReadOnly lets the agent list assets and read files, but not run commands or write files
	ReadOnly     bool   `json:"readOnly"`
	ClientIp     string `xorm:"varchar(100)" json:"clientIp"`
	ExpireTime   string `xorm:"varchar(100)" json:"expireTime"`
	LastUsedTime string `xorm:"varchar(100)" json:"lastUsedTime"`
	IsRevoked    bool   `json:"isRevoked"`
	RevokedBy    string `xorm:"varchar(200)" json:"revokedBy"`
}

func (token *AgentToken) GetId() string {
	return util.GetIdFromOwnerAndName(token.Owner, token.Name)
}

func (token *AgentToken) IsActive(now time.Time) bool {
	expireTime, err := time.Parse(time.RFC3339, token.ExpireTime)
	return !token.IsRevoked && err == nil && now.Before(expireTime)
}

func (token *AgentToken) GetDisplayName() string {
	if token.DisplayName != "" {
		return token.DisplayName
	}
	return token.Name
}

func newAgentTokenValue() (string, error) {
	b := make([]byte, 20)
	_, err := rand.Read(b)
	if err != nil {
		return "", err
	}
	return agentTokenPrefix + strings.ToLower(base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(b)), nil
}

// AddAgentToken issues a token for the user and returns the token itself, which is not kept.
func AddAgentToken(token *AgentToken, hours int) (*AgentToken, string, error) {
	if hours <= 0 {
		hours = AgentTokenDefaultHours
	}
	if hours > AgentTokenMaxHours {
		return nil, "", fmt.Errorf("an agent token can last at most %d days", AgentTokenMaxHours/24)
	}
	if runes := []rune(strings.TrimSpace(token.DisplayName)); len(runes) > 100 {
		token.DisplayName = string(runes[:100])
	} else {
		token.DisplayName = string(runes)
	}

	assets := []string{}
	for _, name := range token.Assets {
		name = strings.TrimSpace(name)
		if name == "" {
			continue
		}
		asset, err := getAsset(token.Owner, name)
		if err != nil {
			return nil, "", err
		}
		if asset == nil {
			return nil, "", fmt.Errorf("the asset: %s does not exist", name)
		}
		assets = append(assets, name)
	}

	value, err := newAgentTokenValue()
	if err != nil {
		return nil, "", err
	}

	now := time.Now()
	res := &AgentToken{
		Owner:       token.Owner,
		Name:        util.GenerateId(),
		CreatedTime: now.Format(time.RFC3339),
		DisplayName: token.DisplayName,
		Hash:        getClientTokenHash(value),
		User:        token.User,
		Assets:      assets,
		ReadOnly:    token.ReadOnly,
		ClientIp:    token.ClientIp,
		ExpireTime:  now.Add(time.Duration(hours) * time.Hour).Format(time.RFC3339),
	}
	_, err = adapter.engine.Insert(res)
	if err != nil {
		return nil, "", err
	}
	return res, value, nil
}

// GetAgentTokenByValue returns the active token, nil when it is unknown, revoked or expired.
func GetAgentTokenByValue(value string) (*AgentToken, error) {
	if !strings.HasPrefix(value, agentTokenPrefix) {
		return nil, nil
	}

	token := &AgentToken{}
	existed, err := adapter.engine.Where("hash = ?", getClientTokenHash(value)).Get(token)
	if err != nil {
		return nil, err
	}
	if !existed || !token.IsActive(time.Now()) {
		return nil, nil
	}
	return token, nil
}

func GetAgentToken(id string) (*AgentToken, error) {
	owner, name, ok := strings.Cut(id, "/")
	if !ok {
		return nil, fmt.Errorf("invalid id of an agent token: %s", id)
	}
	token := &AgentToken{Owner: owner, Name: name}
	existed, err := adapter.engine.Get(token)
	if err != nil {
		return nil, err
	}
	if !existed {
		return nil, nil
	}
	return token, nil
}

// GetAgentTokens returns the tokens of the organization that are not revoked or expired, of
// all its users when userId is empty.
func GetAgentTokens(owner string, userId string) ([]*AgentToken, error) {
	tokens := []*AgentToken{}
	err := adapter.engine.Desc("created_time").Find(&tokens, &AgentToken{Owner: owner, User: userId})
	if err != nil {
		return nil, err
	}

	res := []*AgentToken{}
	now := time.Now()
	for _, token := range tokens {
		if token.IsActive(now) {
			res = append(res, token)
		}
	}
	return res, nil
}

// RevokeAgentToken revokes the token and ends the sessions of its agent.
func RevokeAgentToken(token *AgentToken, by string) error {
	_, err := adapter.engine.ID(core.PK{token.Owner, token.Name}).Cols("is_revoked", "revoked_by").
		Update(&AgentToken{IsRevoked: true, RevokedBy: by})
	if err != nil {
		return err
	}
	token.IsRevoked = true
	token.RevokedBy = by
	closeAgentTokenSessions(token.Name, fmt.Sprintf("The agent token has been revoked by %s", by))
	return nil
}

func (token *AgentToken) touch() {
	now := time.Now()
	lastUsed, err := time.Parse(time.RFC3339, token.LastUsedTime)
	if err == nil && now.Sub(lastUsed) < time.Minute {
		return
	}
	token.LastUsedTime = now.Format(time.RFC3339)
	_, _ = adapter.engine.ID(core.PK{token.Owner, token.Name}).Cols("last_used_time").Update(&AgentToken{LastUsedTime: token.LastUsedTime})
}
