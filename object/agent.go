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
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/beego/beego/logs"
	"github.com/casdoor/casdoor-go-sdk/casdoorsdk"
	"github.com/casvisor/casvisor/util"
	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"
)

const SessionModeAgent = "agent"

const (
	// AgentReviewWait is how long a call of an agent waits for a command to be reviewed before
	// it tells the agent to ask again, shorter than the time MCP clients give a call
	AgentReviewWait = 50 * time.Second

	agentIdleTimeout      = 30 * time.Minute
	agentDefaultTimeout   = 120
	agentMaxTimeout       = 1800
	agentOutputHeadLimit  = 16 * 1024
	agentOutputTailLimit  = 48 * 1024
	agentReadDefaultLimit = 256 * 1024
	agentReadMaxLimit     = 1024 * 1024
	AgentWriteLimit       = 1024 * 1024
	agentRecordDiffLimit  = 32 * 1024
	agentMaxListedAssets  = 200
	agentCommandProtocol  = "mcp"
)

// AgentResult is what a tool of the MCP server returns to the agent.
type AgentResult struct {
	Text    string
	IsError bool
}

func agentError(format string, args ...interface{}) *AgentResult {
	return &AgentResult{Text: fmt.Sprintf(format, args...), IsError: true}
}

// AgentCaller is an AI agent calling the tools with an agent token, on behalf of its user.
type AgentCaller struct {
	Token     *AgentToken
	User      *casdoorsdk.User
	ClientIp  string
	UserAgent string
	// BaseUrl is where Casvisor is reached, to tell the user where to approve
	BaseUrl string
}

type agentUser struct {
	user    *casdoorsdk.User
	checked time.Time
}

var agentUsers sync.Map

// getAgentUser reads the user of an agent token, again at most once a minute, and keeps the one
// read before when Casdoor can't be reached.
func getAgentUser(userId string) (*casdoorsdk.User, error) {
	value, ok := agentUsers.Load(userId)
	if ok && time.Since(value.(*agentUser).checked) < time.Minute {
		return value.(*agentUser).user, nil
	}

	owner, name, found := strings.Cut(userId, "/")
	if !found {
		return nil, fmt.Errorf("invalid user of the agent token: %s", userId)
	}
	user, err := GetCasdoorUser(owner, name)
	if err != nil {
		if IsLocalAuth() || errors.Is(err, ErrUserNotAllowed) {
			agentUsers.Delete(userId)
			return nil, nil
		}
		if ok {
			logs.Warning("failed to read the user: %s from Casdoor: %s", userId, err.Error())
			return value.(*agentUser).user, nil
		}
		return nil, err
	}
	if !IsUserAllowedToSignin(userId) {
		agentUsers.Delete(userId)
		return nil, nil
	}
	agentUsers.Store(userId, &agentUser{user: user, checked: time.Now()})
	return user, nil
}

// NewAgentCaller returns the caller of a token, with an error when its user may no longer sign in.
func NewAgentCaller(token *AgentToken, clientIp string, userAgent string, baseUrl string) (*AgentCaller, error) {
	user, err := getAgentUser(token.User)
	if err != nil {
		return nil, err
	}
	if user == nil {
		return nil, fmt.Errorf("the user: %s of the agent token has been deleted or forbidden", token.User)
	}
	token.touch()
	return &AgentCaller{Token: token, User: user, ClientIp: clientIp, UserAgent: userAgent, BaseUrl: baseUrl}, nil
}

type agentSession struct {
	id        string
	tokenName string
	expire    time.Time
	lastUsed  time.Time

	// the calls of the session share one SSH connection, so that a server keeps what one call
	// leaves for the next, like the working directory of a shell would
	mu     sync.Mutex
	client *ssh.Client
	host   *jobHost
}

// connect returns the SSH connection of the session, dialing it again when it has gone.
func (s *agentSession) connect(target *Asset) (*ssh.Client, *jobHost, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.client != nil {
		_, _, err := s.client.SendRequest("keepalive@openssh.com", true, nil)
		if err == nil {
			return s.client, s.host, nil
		}
		_ = s.client.Close()
		s.client, s.host = nil, nil
	}

	client, err := DialSsh(target)
	if err != nil {
		return nil, nil, err
	}
	host, err := detectJobHost(client)
	if err != nil {
		_ = client.Close()
		return nil, nil, err
	}
	s.client, s.host = client, host
	return client, host, nil
}

// drop closes the connection, so that the next call dials again.
func (s *agentSession) drop(client *ssh.Client) {
	s.mu.Lock()
	if s.client == client {
		s.client, s.host = nil, nil
	}
	s.mu.Unlock()
	_ = client.Close()
}

func (s *agentSession) close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.client != nil {
		_ = s.client.Close()
		s.client, s.host = nil, nil
	}
}

var (
	agentSessionsMu sync.Mutex
	agentSessions   = map[string]*agentSession{}
	// agentSessionTokens maps the sessions of agents, closed ones too, to their tokens
	agentSessionTokens sync.Map
)

// getSession returns the session that the calls of the agent on the asset as the account are
// recorded in, opened on the first call and ended when the agent has been idle for a while.
func (c *AgentCaller) getSession(asset *Asset, account string) (*agentSession, error) {
	key := c.Token.Name + "\n" + asset.GetId() + "\n" + account
	now := time.Now()

	agentSessionsMu.Lock()
	defer agentSessionsMu.Unlock()
	if s := agentSessions[key]; s != nil {
		s.lastUsed = now
		return s, nil
	}

	label := "AI agent: " + c.Token.GetDisplayName()
	session := &Session{
		Account:       account,
		Creator:       c.Token.User,
		ClientIp:      c.ClientIp,
		UserAgent:     truncateRunes(c.UserAgent, 200),
		ClientIpDesc:  util.GetDescFromIP(c.ClientIp),
		UserAgentDesc: truncateRunes(label, 100),
	}
	_, err := CreateSession(session, asset.GetId(), SessionModeAgent, []string{})
	if err != nil {
		return nil, err
	}
	sessionId := session.GetId()
	session.Target = truncateRunes(label, 600)
	session.Status = Connected
	session.StartTime = util.GetCurrentTime()
	session.Reviewed = true
	_, err = UpdateSession(sessionId, session)
	if err != nil {
		return nil, err
	}

	expire, _ := time.Parse(time.RFC3339, c.Token.ExpireTime)
	s := &agentSession{id: sessionId, tokenName: c.Token.Name, expire: expire, lastUsed: now}
	agentSessions[key] = s
	agentSessionTokens.Store(sessionId, c.Token.GetId())
	AddSessionCloser(sessionId, func(code int, msg string) {
		agentSessionsMu.Lock()
		if agentSessions[key] == s {
			delete(agentSessions, key)
		}
		agentSessionsMu.Unlock()
		s.close()
	})
	AddLiveSession(sessionId, &LiveSession{User: c.User, AssetId: asset.GetId(), Account: account, ClientIp: c.ClientIp, OnActions: func(actions []string) {}})
	return s, nil
}

func truncateRunes(s string, n int) string {
	if runes := []rune(s); len(runes) > n {
		return string(runes[:n])
	}
	return s
}

// GetAgentTokenOfSession returns the id of the agent token a session of an agent was opened with.
func GetAgentTokenOfSession(sessionId string) string {
	value, ok := agentSessionTokens.Load(sessionId)
	if !ok {
		return ""
	}
	return value.(string)
}

func closeAgentSessions(match func(s *agentSession) bool, message string) {
	ids := []string{}
	agentSessionsMu.Lock()
	for _, s := range agentSessions {
		if match(s) {
			ids = append(ids, s.id)
		}
	}
	agentSessionsMu.Unlock()

	for _, id := range ids {
		err := CloseSession(id, 0, message)
		if err != nil {
			logs.Error("failed to close the session of an agent: %s: %s", id, err.Error())
		}
	}
}

func closeAgentTokenSessions(tokenName string, message string) {
	closeAgentSessions(func(s *agentSession) bool { return s.tokenName == tokenName }, message)
}

// StartAgentSessionChecker ends the sessions that Casvisor left open when it stopped, and then,
// every minute, the sessions of agents that have been idle for half an hour or whose token has expired.
func StartAgentSessionChecker() {
	sessions := []*Session{}
	err := adapter.engine.Where("mode = ? and status = ?", SessionModeAgent, Connected).Find(&sessions)
	if err != nil {
		logs.Error("failed to read the sessions of agents: %s", err.Error())
	}
	for _, session := range sessions {
		err = CloseDBSession(session.GetId(), 0, "Casvisor has restarted")
		if err != nil {
			logs.Error("failed to close the session of an agent: %s: %s", session.GetId(), err.Error())
		}
	}

	go func() {
		for range time.Tick(time.Minute) {
			now := time.Now()
			closeAgentSessions(func(s *agentSession) bool { return now.After(s.expire) }, "The agent token has expired")
			closeAgentSessions(func(s *agentSession) bool { return now.Sub(s.lastUsed) > agentIdleTimeout },
				fmt.Sprintf("The agent has been idle for %d minutes", int(agentIdleTimeout.Minutes())))
		}
	}()
}

// resolveAsset finds the asset by its name for the agent and checks that the user may reach it
// as the account with the action, through an agent. It returns the asset, the asset with the
// credentials of the account to connect with, and the account, "" for the asset's own.
func (c *AgentCaller) resolveAsset(name string, account string, action string) (*Asset, *Asset, string, error) {
	name = strings.TrimSpace(name)
	if owner, rest, ok := strings.Cut(name, "/"); ok {
		if owner != c.Token.Owner {
			return nil, nil, "", fmt.Errorf("the asset: %s is not in the organization: %s", name, c.Token.Owner)
		}
		name = rest
	}
	if name == "" {
		return nil, nil, "", fmt.Errorf("the asset is required, call list_assets to see the assets you can reach")
	}
	if len(c.Token.Assets) != 0 && !slices.Contains(c.Token.Assets, name) {
		return nil, nil, "", fmt.Errorf("this agent token does not cover the asset: %s, call list_assets to see the assets you can reach", name)
	}

	asset, err := getAsset(c.Token.Owner, name)
	if err != nil {
		return nil, nil, "", err
	}
	if asset == nil {
		return nil, nil, "", fmt.Errorf("the asset: %s does not exist, call list_assets to see the assets you can reach", name)
	}
	if !strings.EqualFold(asset.Protocol, "SSH") {
		return nil, nil, "", fmt.Errorf("the asset: %s is a %s asset, agents can only reach SSH assets", name, asset.Protocol)
	}

	account = strings.TrimSpace(account)
	if account == "" {
		accounts, err := GetAllowedAccounts(c.User, asset, c.ClientIp)
		if err != nil {
			return nil, nil, "", err
		}
		if len(accounts) > 1 && !accounts[0].IsDefault {
			names := []string{}
			for _, info := range accounts {
				names = append(names, info.Username)
			}
			return nil, nil, "", fmt.Errorf("choose the account to reach the asset: %s as, one of: %s", name, strings.Join(names, ", "))
		}
		if len(accounts) > 0 && !accounts[0].IsDefault {
			account = accounts[0].Username
		}
	}
	if account == asset.Username {
		account = ""
	}

	actions, err := GetAssetAccountActions(c.User, asset, &account, c.ClientIp)
	if err != nil {
		return nil, nil, "", err
	}
	if !slices.Contains(actions, ActionConnect) {
		if account != "" {
			return nil, nil, "", fmt.Errorf("you have no permission to reach the asset: %s as the account: %s", name, account)
		}
		return nil, nil, "", fmt.Errorf("you have no permission to reach the asset: %s", name)
	}
	if action == ActionDownload && !slices.Contains(actions, ActionDownload) {
		return nil, nil, "", fmt.Errorf("you have no permission to download files from the asset: %s", name)
	}
	if action == ActionUpload && !slices.Contains(actions, ActionUpload) {
		return nil, nil, "", fmt.Errorf("you have no permission to upload files to the asset: %s", name)
	}
	err = CheckConnectMethod(c.User, asset, account, ConnectMethodAgent)
	if err != nil {
		return nil, nil, "", err
	}

	target, err := asset.WithAccount(account)
	if err != nil {
		return nil, nil, "", err
	}
	if target.Username == "" {
		return nil, nil, "", fmt.Errorf("the asset: %s has no username, ask the administrator to set its account", name)
	}
	return asset, target, account, nil
}

// checkCommand applies the command rules to what the agent is about to do, ruleText being what
// the rules match and text what is recorded and shown to the reviewers. It returns the command
// to record once it has run, or the result to give the agent when it may not run now.
func (c *AgentCaller) checkCommand(asset *Asset, sessionId string, ruleText string, text string) (*Command, *AgentResult, error) {
	command := &Command{
		Owner:    asset.Owner,
		Session:  sessionId,
		Asset:    asset.GetId(),
		User:     c.Token.User,
		ClientIp: c.ClientIp,
		Text:     text,
		Protocol: agentCommandProtocol,
	}
	rule, err := matchJobRule(c.User, asset, ruleText)
	if err != nil {
		return nil, nil, err
	}
	if rule == nil {
		return command, nil, nil
	}
	command.Action = rule.Action
	command.Rule = rule.GetId()

	switch rule.Action {
	case CommandActionBlock:
		command.Error = fmt.Sprintf("the command is blocked by the rule: %s", rule.GetDisplayName())
		err = AddCommand(command)
		if err != nil {
			return nil, nil, err
		}
		return nil, agentError("Blocked: %s. Do not try to do the same thing in another way, tell the user that the rule does not allow it.", command.Error), nil
	case CommandActionReview:
		review, err := FindCommandReview(asset.Owner, sessionId, text)
		if err != nil {
			return nil, nil, err
		}
		if review == nil {
			review, err = AddCommandReview(command, rule)
			if err != nil {
				return nil, nil, err
			}
		}
		review, err = WaitCommandReviewFor(review.GetId(), AgentReviewWait)
		if err != nil {
			return nil, nil, err
		}
		command.Review = review.Name
		command.Reviewer = review.Reviewer
		switch review.Status {
		case CommandReviewPending:
			who := "an administrator has to approve this"
			if !rule.AdminOnly && c.BaseUrl != "" {
				who = fmt.Sprintf("the user has to approve this at %s/agent-reviews, or an administrator does,", c.BaseUrl)
			} else if !rule.AdminOnly {
				who = "the user has to approve this on the Agent approvals page of Casvisor, or an administrator does,"
			}
			return nil, agentError("Waiting for approval: %s by the rule: %s (request %s). "+
				"It has not run. Tell the user it is waiting for approval and where to approve it, then call this tool again with exactly the same arguments "+
				"in a minute or two to run it once it is approved. The request expires in %d minutes.",
				who, rule.GetDisplayName(), review.Name, int(CommandReviewTimeout.Minutes())), nil
		case CommandReviewUsed:
			return command, nil, nil
		}
		command.Error = review.GetReviewOutcome()
		err = AddCommand(command)
		if err != nil {
			return nil, nil, err
		}
		return nil, agentError("Not run: %s. Do not try to do the same thing in another way, tell the user.", command.Error), nil
	}
	return command, nil, nil
}

func (c *AgentCaller) recordCommand(command *Command, start time.Time, runErr error) {
	command.CreatedTime = start.Format(time.RFC3339)
	command.Duration = time.Since(start).Milliseconds()
	if runErr != nil {
		command.Error = truncateRunes(runErr.Error(), 1000)
	}
	err := AddCommand(command)
	if err != nil {
		logs.Error("failed to record the command of an agent: %s", err.Error())
	}
}

type agentAsset struct {
	Name        string   `json:"name"`
	DisplayName string   `json:"displayName,omitempty"`
	Description string   `json:"description,omitempty"`
	Os          string   `json:"os,omitempty"`
	Tag         string   `json:"tag,omitempty"`
	Accounts    []string `json:"accounts,omitempty"`
}

// ListAssets lists the SSH assets the agent may reach.
func (c *AgentCaller) ListAssets() (*AgentResult, error) {
	assets, err := GetAssets(c.Token.Owner)
	if err != nil {
		return nil, err
	}

	candidates := []*Asset{}
	for _, asset := range assets {
		if !strings.EqualFold(asset.Protocol, "SSH") {
			continue
		}
		if len(c.Token.Assets) != 0 && !slices.Contains(c.Token.Assets, asset.Name) {
			continue
		}
		candidates = append(candidates, asset)
	}
	if len(candidates) != 0 && !hasAllAssets(c.User, candidates[0]) {
		candidates, err = FilterAllowedAssets(c.User, candidates, c.ClientIp)
		if err != nil {
			return nil, err
		}
	}

	res := []agentAsset{}
	for _, asset := range candidates {
		if len(res) >= agentMaxListedAssets {
			break
		}
		if CheckConnectMethod(c.User, asset, "", ConnectMethodAgent) != nil {
			continue
		}
		info := agentAsset{Name: asset.Name, DisplayName: asset.DisplayName, Description: asset.Description, Os: asset.Os, Tag: asset.Tag}
		accounts, err := GetAllowedAccounts(c.User, asset, c.ClientIp)
		if err != nil {
			return nil, err
		}
		for _, account := range accounts {
			info.Accounts = append(info.Accounts, account.Username)
		}
		res = append(res, info)
	}
	if len(res) == 0 {
		return &AgentResult{Text: "You can reach no SSH assets with this agent token. Ask an administrator for a permission."}, nil
	}

	data, err := json.MarshalIndent(res, "", "  ")
	if err != nil {
		return nil, err
	}
	text := string(data)
	if c.Token.ReadOnly {
		text += "\n\nThis agent token is read-only: you can read files, but not run commands or write files."
	}
	return &AgentResult{Text: text}, nil
}

// agentOutput keeps the start and the end of what a command prints.
type agentOutput struct {
	mu    sync.Mutex
	head  []byte
	tail  []byte
	total int64
}

func (o *agentOutput) Write(p []byte) (int, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	n := len(p)
	o.total += int64(n)
	if room := agentOutputHeadLimit - len(o.head); room > 0 {
		take := min(room, len(p))
		o.head = append(o.head, p[:take]...)
		p = p[take:]
	}
	o.tail = append(o.tail, p...)
	if len(o.tail) > 2*agentOutputTailLimit {
		o.tail = append([]byte(nil), o.tail[len(o.tail)-agentOutputTailLimit:]...)
	}
	return n, nil
}

func (o *agentOutput) String() string {
	o.mu.Lock()
	defer o.mu.Unlock()
	tail := o.tail
	if len(tail) > agentOutputTailLimit {
		tail = tail[len(tail)-agentOutputTailLimit:]
	}
	res := string(o.head)
	if omitted := o.total - int64(len(o.head)) - int64(len(tail)); omitted > 0 {
		res += fmt.Sprintf("\n[... %d bytes omitted ...]\n", omitted)
	}
	res += string(tail)
	return strings.ToValidUTF8(res, "�")
}

// Exec runs a command on the asset.
func (c *AgentCaller) Exec(assetName string, account string, text string, timeout int) (*AgentResult, error) {
	if c.Token.ReadOnly {
		return agentError("This agent token is read-only, it can not run commands."), nil
	}
	if strings.TrimSpace(text) == "" {
		return agentError("The command is empty."), nil
	}
	if timeout <= 0 {
		timeout = agentDefaultTimeout
	}
	timeout = min(timeout, agentMaxTimeout)

	asset, target, account, err := c.resolveAsset(assetName, account, "")
	if err != nil {
		return agentError("%s", err.Error()), nil
	}
	s, err := c.getSession(asset, account)
	if err != nil {
		return nil, err
	}
	command, res, err := c.checkCommand(asset, s.id, text, text)
	if err != nil || res != nil {
		return res, err
	}

	start := time.Now()
	client, host, err := s.connect(target)
	if err != nil {
		c.recordCommand(command, start, fmt.Errorf("failed to connect: %s", err.Error()))
		return agentError("Failed to connect to the asset: %s: %s", asset.Name, err.Error()), nil
	}

	// a command that outlives its timeout takes the connection down with it
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(timeout+10)*time.Second)
	defer cancel()
	stop := context.AfterFunc(ctx, func() { s.drop(client) })
	defer stop()

	run := text
	if host.unix {
		run = "sh -c " + shellQuote(text)
		if host.timeout {
			run = fmt.Sprintf("timeout -k 5 %d %s", timeout, run)
		}
	}

	output := &agentOutput{}
	code, err := runSshCommand(client, run, "", output, output)
	if err != nil && ctx.Err() == nil {
		s.drop(client)
	}
	timedOut := ctx.Err() != nil || (host.unix && host.timeout && code == 124)
	if timedOut {
		err = fmt.Errorf("timed out after %d seconds", timeout)
	}
	c.recordCommand(command, start, err)

	out := output.String()
	if out == "" {
		out = "(no output)"
	}
	if err != nil {
		return agentError("%s\n\n%s", err.Error(), out), nil
	}
	return &AgentResult{Text: fmt.Sprintf("Exit code: %d\n\n%s", code, out)}, nil
}

func openAgentSftp(s *agentSession, target *Asset) (*sftp.Client, func(), error) {
	client, _, err := s.connect(target)
	if err != nil {
		return nil, nil, err
	}
	sftpClient, err := sftp.NewClient(client)
	if err != nil {
		s.drop(client)
		return nil, nil, fmt.Errorf("failed to open SFTP: %s", err.Error())
	}
	return sftpClient, func() { _ = sftpClient.Close() }, nil
}

// readAgentFile reads at most limit bytes of the file from offset, and tells the size of the file
// and whether it exists.
func readAgentFile(sftpClient *sftp.Client, path string, offset int64, limit int) ([]byte, int64, bool, error) {
	file, err := sftpClient.Open(getSftpPath(path))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, 0, false, nil
		}
		return nil, 0, false, err
	}
	defer file.Close()

	info, err := file.Stat()
	if err != nil {
		return nil, 0, true, err
	}
	if info.IsDir() {
		return nil, 0, true, fmt.Errorf("%s is a directory, list it with exec instead", path)
	}
	if offset > 0 {
		_, err = file.Seek(offset, io.SeekStart)
		if err != nil {
			return nil, 0, true, err
		}
	}
	data, err := io.ReadAll(io.LimitReader(file, int64(limit)))
	return data, info.Size(), true, err
}

// ReadFile reads a text file on the asset.
func (c *AgentCaller) ReadFile(assetName string, account string, path string, offset int64, limit int) (*AgentResult, error) {
	path = strings.TrimSpace(path)
	if path == "" {
		return agentError("The path is empty."), nil
	}
	if offset < 0 {
		offset = 0
	}
	if limit <= 0 {
		limit = agentReadDefaultLimit
	}
	limit = min(limit, agentReadMaxLimit)

	asset, target, account, err := c.resolveAsset(assetName, account, ActionDownload)
	if err != nil {
		return agentError("%s", err.Error()), nil
	}
	s, err := c.getSession(asset, account)
	if err != nil {
		return nil, err
	}
	text := "sftp get " + path
	command, res, err := c.checkCommand(asset, s.id, text, text)
	if err != nil || res != nil {
		return res, err
	}

	start := time.Now()
	sftpClient, closeSftp, err := openAgentSftp(s, target)
	if err != nil {
		c.recordCommand(command, start, err)
		return agentError("Failed to connect to the asset: %s: %s", asset.Name, err.Error()), nil
	}
	defer closeSftp()

	data, size, existed, err := readAgentFile(sftpClient, path, offset, limit)
	if err == nil && !existed {
		err = fmt.Errorf("%s does not exist", path)
	}
	c.recordCommand(command, start, err)
	if err != nil {
		return agentError("Failed to read the file: %s", err.Error()), nil
	}
	if bytes.IndexByte(data, 0) >= 0 {
		return &AgentResult{Text: fmt.Sprintf("%s is a binary file of %d bytes, which is not shown.", path, size)}, nil
	}

	end := offset + int64(len(data))
	header := fmt.Sprintf("%s (%d bytes)", path, size)
	if offset > 0 || end < size {
		header += fmt.Sprintf(", bytes %d to %d", offset, end)
		if end < size {
			header += fmt.Sprintf(", call again with offset %d for more", end)
		}
	}
	return &AgentResult{Text: header + "\n\n" + strings.ToValidUTF8(string(data), "�")}, nil
}

// WriteFile writes a text file on the asset. The reviewers of a Review rule see the change as a diff.
func (c *AgentCaller) WriteFile(assetName string, account string, path string, content string) (*AgentResult, error) {
	if c.Token.ReadOnly {
		return agentError("This agent token is read-only, it can not write files."), nil
	}
	path = strings.TrimSpace(path)
	if path == "" {
		return agentError("The path is empty."), nil
	}
	if len(content) > AgentWriteLimit {
		return agentError("The content is larger than %d bytes.", AgentWriteLimit), nil
	}

	asset, target, account, err := c.resolveAsset(assetName, account, ActionUpload)
	if err != nil {
		return agentError("%s", err.Error()), nil
	}
	s, err := c.getSession(asset, account)
	if err != nil {
		return nil, err
	}

	sftpClient, closeSftp, err := openAgentSftp(s, target)
	if err != nil {
		return agentError("Failed to connect to the asset: %s: %s", asset.Name, err.Error()), nil
	}
	defer closeSftp()

	old, size, existed, err := readAgentFile(sftpClient, path, 0, AgentWriteLimit+1)
	if err != nil {
		return agentError("Failed to read the file to change: %s", err.Error()), nil
	}
	oldSum := sha256.Sum256(old)

	ruleText := "sftp put " + path
	var change string
	switch {
	case !existed:
		change = getUnifiedDiff(path, "", content)
	case int64(len(old)) != size || len(old) > AgentWriteLimit || bytes.IndexByte(old, 0) >= 0:
		change = fmt.Sprintf("replaces a file of %d bytes that is not shown", size)
	default:
		change = getUnifiedDiff(path, string(old), content)
	}
	if change == "" {
		return &AgentResult{Text: fmt.Sprintf("%s already has this content, nothing is written.", path)}, nil
	}
	command, res, err := c.checkCommand(asset, s.id, ruleText, ruleText+"\n"+truncateBytes(change, agentRecordDiffLimit))
	if err != nil || res != nil {
		return res, err
	}

	start := time.Now()
	now, _, _, err := readAgentFile(sftpClient, path, 0, AgentWriteLimit+1)
	if err == nil && sha256.Sum256(now) != oldSum {
		err = fmt.Errorf("%s has changed since it was read, read it again and write the change again", path)
	}
	if err == nil {
		err = writeAgentFile(sftpClient, path, content)
	}
	c.recordCommand(command, start, err)
	if err != nil {
		return agentError("Failed to write the file: %s", err.Error()), nil
	}

	added, removed := countDiffLines(change)
	return &AgentResult{Text: fmt.Sprintf("Wrote %d bytes to %s (+%d -%d lines).", len(content), path, added, removed)}, nil
}

func writeAgentFile(sftpClient *sftp.Client, path string, content string) error {
	file, err := sftpClient.OpenFile(getSftpPath(path), os.O_WRONLY|os.O_CREATE|os.O_TRUNC)
	if err != nil {
		return err
	}
	_, err = file.Write([]byte(content))
	closeErr := file.Close()
	if err == nil {
		err = closeErr
	}
	return err
}

func truncateBytes(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return strings.ToValidUTF8(s[:n], "") + "\n[... truncated ...]"
}
