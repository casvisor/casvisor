// Copyright 2024 The casbin Authors. All Rights Reserved.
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
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/beego/beego/logs"
	"github.com/casvisor/casvisor/util"
	"xorm.io/core"
)

const (
	NoConnect    = "no_connect"
	Connecting   = "connecting"
	Connected    = "connected"
	Disconnected = "disconnected"
)

// TunnelCredential is the username and password typed to connect to an asset that keeps none.
type TunnelCredential struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

type Session struct {
	Owner       string `xorm:"varchar(100) notnull pk" json:"owner"`
	Name        string `xorm:"varchar(100) notnull pk" json:"name"`
	CreatedTime string `xorm:"varchar(100)" json:"createdTime"`

	StartTime string `xorm:"varchar(100)" json:"startTime"`
	EndTime   string `xorm:"varchar(100)" json:"endTime"`

	Protocol      string `xorm:"varchar(20)" json:"protocol"`
	Asset         string `xorm:"varchar(200) index" json:"asset"`
	Account       string `xorm:"varchar(100)" json:"account"`
	Target        string `xorm:"varchar(600)" json:"target"`
	Creator       string `xorm:"varchar(36) index" json:"creator"`
	ClientIp      string `xorm:"varchar(200)" json:"clientIp"`
	UserAgent     string `xorm:"varchar(200)" json:"userAgent"`
	ClientIpDesc  string `xorm:"varchar(100)" json:"clientIpDesc"`
	UserAgentDesc string `xorm:"varchar(100)" json:"userAgentDesc"`
	Width         int    `json:"width"`
	Height        int    `json:"height"`
	Status        string `xorm:"varchar(20) index" json:"status"`
	Code          int    `json:"code"`
	Message       string `json:"message"`

	Mode       string   `xorm:"varchar(10)" json:"mode"`
	Operations []string `xorm:"json varchar(1000)" json:"operations"`
	Watermark  string   `xorm:"varchar(300)" json:"watermark"`

	Reviewed     bool     `json:"reviewed"`
	CommandCount int64    `json:"commandCount"`
	Recordings   []string `xorm:"json mediumtext" json:"recordings"`
}

func (s *Session) GetId() string {
	return util.GetIdFromOwnerAndName(s.Owner, s.Name)
}

func GetSessionCount(owner, status, field, value string) (int64, error) {
	session := GetSession(owner, -1, -1, field, value, "", "")
	return session.Count(&Session{Status: status})
}

func GetSessions(owner string) ([]*Session, error) {
	sessions := []*Session{}
	err := adapter.engine.Desc("created_time").Find(&sessions, &Session{Owner: owner})
	if err != nil {
		return sessions, err
	}

	return sessions, nil
}

func GetPaginationSessions(owner, status string, offset, limit int, field, value, sortField, sortOrder string) ([]*Session, error) {
	sessions := []*Session{}
	session := GetSession(owner, offset, limit, field, value, sortField, sortOrder)
	err := session.Find(&sessions, &Session{Status: status})
	if err != nil {
		return sessions, err
	}

	return sessions, nil
}

func GetSessionsByStatus(statuses []string) ([]*Session, error) {
	sessions := []*Session{}
	err := adapter.engine.In("status", statuses).Find(&sessions)
	if err != nil {
		return sessions, err
	}
	return sessions, nil
}

func getSession(owner string, name string) (*Session, error) {
	if owner == "" || name == "" {
		return nil, nil
	}

	session := Session{Owner: owner, Name: name}
	existed, err := adapter.engine.Get(&session)
	if err != nil {
		return &session, err
	}

	if existed {
		return &session, nil
	} else {
		return nil, nil
	}
}

func GetConnSession(id string) (*Session, error) {
	owner, name := util.GetOwnerAndNameFromIdNoCheck(id)
	return getSession(owner, name)
}

// IsOwnRecording tells whether a recording was made in the session's organization.
func (s *Session) IsOwnRecording(name string) bool {
	return strings.HasPrefix(name, s.Owner+"/")
}

func (s *Session) GetOwnRecordings() []string {
	res := []string{}
	for _, name := range s.Recordings {
		if s.IsOwnRecording(name) {
			res = append(res, name)
		}
	}
	return res
}

// ClaimSession lets one tunnel take a session that has not been connected yet,
// so that a session id can't be connected again while or after it is used.
func ClaimSession(id string) (bool, error) {
	owner, name := util.GetOwnerAndNameFromIdNoCheck(id)
	affected, err := adapter.engine.Where("owner = ? and name = ? and status = ?", owner, name, NoConnect).Cols("status").Update(&Session{Status: Connecting})
	if err != nil {
		return false, err
	}
	return affected == 1, nil
}

func UpdateSession(id string, session *Session, columns ...string) (bool, error) {
	owner, name := util.GetOwnerAndNameFromId(id)
	oldSession, err := getSession(owner, name)
	if err != nil {
		return false, err
	} else if oldSession == nil {
		return false, nil
	}

	if len(columns) == 0 {
		// the recordings are only added by AddSessionRecording, while the session is live
		_, err := adapter.engine.ID(core.PK{owner, name}).AllCols().Omit("recordings").Update(session)
		if err != nil {
			return false, err
		}
	} else {
		_, err := adapter.engine.ID(core.PK{owner, name}).Cols(columns...).Update(session)
		if err != nil {
			return false, err
		}
	}

	if oldSession.Status != Connected && session.Status == Connected {
		newSession, err := getSession(owner, name)
		if err == nil && newSession != nil {
			forwardSession(newSession, true)
		}
	}
	return true, nil
}

var recordingMutex sync.Mutex

// AddSessionRecording notes a recording file of the session; a session of the
// SSH gateway can show more than one terminal.
func AddSessionRecording(id string, name string) error {
	recordingMutex.Lock()
	defer recordingMutex.Unlock()

	owner, name0 := util.GetOwnerAndNameFromId(id)
	session, err := getSession(owner, name0)
	if err != nil {
		return err
	}
	if session == nil {
		return fmt.Errorf("the session: %s does not exist", id)
	}

	session.Recordings = append(session.Recordings, name)
	_, err = adapter.engine.ID(core.PK{owner, name0}).Cols("recordings").Update(session)
	return err
}

func DeleteSession(session *Session) (bool, error) {
	affected, err := adapter.engine.ID(core.PK{session.Owner, session.Name}).Delete(&Session{})
	if err != nil {
		return false, err
	}

	return affected != 0, nil
}

func DeleteSessionById(id string) (bool, error) {
	owner, name := util.GetOwnerAndNameFromId(id)
	return DeleteSession(&Session{Owner: owner, Name: name})
}

func AddSession(session *Session) (bool, error) {
	affected, err := adapter.engine.Insert(session)
	if err != nil {
		return false, err
	}

	return affected != 0, nil
}

func CreateSession(session *Session, assetId string, mode string, operations []string) (*Session, error) {
	asset, err := GetAsset(assetId)
	if err != nil {
		return nil, err
	}

	if asset == nil {
		return nil, fmt.Errorf("the asset: %s does not exist", assetId)
	}

	session.Owner = asset.Owner
	session.Name = util.GenerateId()
	session.CreatedTime = util.GetCurrentTime()
	session.Protocol = asset.Protocol
	session.Asset = assetId
	session.Status = NoConnect
	session.Mode = mode
	session.Reviewed = false
	session.Operations = operations

	_, err = AddSession(session)
	if err != nil {
		return nil, err
	}

	respSession := &Session{
		Owner:      session.Owner,
		Name:       session.Name,
		Protocol:   asset.Protocol,
		Operations: session.Operations,
		Watermark:  session.Watermark,
	}
	return respSession, nil
}

func CloseDBSession(id string, code int, msg string) error {
	s, err := GetConnSession(id)
	if err != nil {
		return err
	}
	if s == nil {
		return nil
	}

	if s.Status == Disconnected {
		return nil
	}

	s.Status = Disconnected
	s.Code = code
	s.Message = msg
	s.EndTime = util.GetCurrentTime()

	_, err = UpdateSession(id, s)
	if err != nil {
		return err
	}
	if s.Mode == SessionModeKubeconfig {
		err = RevokeKubernetesTokens(id)
		if err != nil {
			return err
		}
	}
	forwardSession(s, false)
	return CancelSessionCommandReviews(id)
}

var mutex sync.Mutex

func CloseSession(id string, code int, msg string) error {
	// The reason is saved before the connection ends, which its tunnel would
	// otherwise record as a normal exit, and a connection that is slow to
	// close does not hold up the other sessions.
	mutex.Lock()
	err := CloseDBSession(id, code, msg)
	mutex.Unlock()

	closeNativeSession(id, code, msg)
	removeLiveSession(id)
	return err
}

// CloseStaleSessions ends the sessions that were connecting or connected when Casvisor stopped,
// as their connections ended with it. A kubeconfig session lives on in its token.
func CloseStaleSessions() {
	sessions := []*Session{}
	err := adapter.engine.Where("(status = ? or status = ?) and (mode is null or mode <> ?)", Connecting, Connected, SessionModeKubeconfig).Find(&sessions)
	if err != nil {
		logs.Error("failed to get the sessions left connected: %s", err.Error())
		return
	}
	for _, session := range sessions {
		err = CloseDBSession(session.GetId(), 0, "Casvisor has restarted")
		if err != nil {
			logs.Error("failed to close the session: %s: %s", session.GetId(), err.Error())
		}
	}
}

func GetActiveSessionCountByClientIp(clientIp string, maxDuration time.Duration) (int64, error) {
	since := time.Now().Add(-maxDuration).Format(time.RFC3339)
	return adapter.engine.Where("client_ip = ? and status = ? and start_time >= ?", clientIp, Connected, since).Count(&Session{})
}
