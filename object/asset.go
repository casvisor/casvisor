// Copyright 2023 The casbin Authors. All Rights Reserved.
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

	"github.com/casvisor/casvisor/util"
	"xorm.io/core"
	"xorm.io/xorm"
)

// ProtocolDesktop is a computer running Casvisor Desktop, reached through its device.
const ProtocolDesktop = "Desktop"

type Asset struct {
	Owner       string `xorm:"varchar(100) notnull pk" json:"owner"`
	Name        string `xorm:"varchar(100) notnull pk" json:"name"`
	CreatedTime string `xorm:"varchar(100)" json:"createdTime"`
	UpdatedTime string `xorm:"varchar(100)" json:"updatedTime"`
	DisplayName string `xorm:"varchar(100)" json:"displayName"`
	Description string `xorm:"varchar(500)" json:"description"`

	Tag      string `xorm:"varchar(100)" json:"tag"`
	Os       string `xorm:"varchar(100)" json:"os"`
	Platform string `xorm:"varchar(100) index" json:"platform"`

	Protocol string `xorm:"varchar(100)" json:"protocol"`
	Host     string `xorm:"varchar(200)" json:"host"`
	Port     int    `json:"port"`
	Username string `xorm:"varchar(100)" json:"username"`
	Password string `xorm:"text" json:"password"`
	Database string `xorm:"varchar(100)" json:"database"`

	PrivateKey string `xorm:"mediumtext" json:"privateKey"`
	// ElevationPassword is what the platform's su or enable asks for
	ElevationPassword string `xorm:"text" json:"elevationPassword"`
	Fingerprint       string `xorm:"varchar(200)" json:"fingerprint"`
	NetworkGateway    string `xorm:"varchar(100)" json:"networkGateway"`

	Nodes []string `xorm:"mediumtext" json:"nodes"`
	// SortIndex puts the asset before the others in the asset list, smaller first, 0 for no place
	SortIndex int `xorm:"sort_index" json:"sortIndex"`

	// WebMode and WebLogin are how a Web asset is opened, and how Casvisor signs in to it for the user
	WebMode  string    `xorm:"varchar(20)" json:"webMode"`
	WebLogin *WebLogin `xorm:"json text" json:"webLogin"`

	// CloudAccount and CloudInstance are the cloud account an asset is synced from, and its server there
	CloudAccount  string `xorm:"varchar(100) index" json:"cloudAccount"`
	CloudInstance string `xorm:"varchar(200)" json:"cloudInstance"`

	Accounts []*AccountInfo `xorm:"-" json:"accounts,omitempty"`
}

func GetAssetCount(owner, field, value string) (int64, error) {
	session := getFilterSession(owner, -1, -1, field, value)
	return session.Count(&Asset{})
}

// getAssetSession sorts on the column when one is given, otherwise the assets with a sort index come
// first, smaller first, and then the newest.
func getAssetSession(owner string, offset, limit int, field, value, sortField, sortOrder string) *xorm.Session {
	if sortField != "" && sortOrder != "" {
		return GetSession(owner, offset, limit, field, value, sortField, sortOrder)
	}
	session := getFilterSession(owner, offset, limit, field, value)
	return session.OrderBy("CASE WHEN sort_index = 0 THEN 1 ELSE 0 END").Asc("sort_index").Desc("created_time")
}

func GetAssets(owner string) ([]*Asset, error) {
	assets := []*Asset{}
	err := getAssetSession(owner, -1, -1, "", "", "", "").Find(&assets)
	if err != nil {
		return assets, err
	}

	return assets, nil
}

func GetPaginationAssets(owner string, offset, limit int, field, value, sortField, sortOrder string) ([]*Asset, error) {
	assets := []*Asset{}
	session := getAssetSession(owner, offset, limit, field, value, sortField, sortOrder)
	err := session.Find(&assets)
	if err != nil {
		return assets, err
	}

	return assets, nil
}

// GetFilteredAssets returns the assets that match the search of the asset list and the keyword, and are
// in the node or below it.
func GetFilteredAssets(owner, node, field, value, keyword, sortField, sortOrder string) ([]*Asset, error) {
	assets := []*Asset{}
	session := getAssetSession(owner, -1, -1, field, value, sortField, sortOrder)
	err := session.Find(&assets)
	if err != nil {
		return assets, err
	}

	assets, err = FilterAssetsByNode(owner, assets, node)
	if err != nil {
		return nil, err
	}
	return FilterAssetsByKeyword(assets, keyword), nil
}

// FilterAssetsByKeyword keeps the assets that have every word of the keyword, ignoring case, in their
// name, display name, host, description, tag, platform, protocol or username.
func FilterAssetsByKeyword(assets []*Asset, keyword string) []*Asset {
	words := strings.Fields(strings.ToLower(keyword))
	if len(words) == 0 {
		return assets
	}

	res := []*Asset{}
	for _, asset := range assets {
		text := strings.ToLower(strings.Join([]string{asset.Name, asset.DisplayName, asset.Host, asset.Description, asset.Tag, asset.Platform, asset.Protocol, asset.Username}, " "))
		matched := true
		for _, word := range words {
			if !strings.Contains(text, word) {
				matched = false
				break
			}
		}
		if matched {
			res = append(res, asset)
		}
	}
	return res
}

func getAsset(owner string, name string) (*Asset, error) {
	if owner == "" || name == "" {
		return nil, nil
	}

	asset := Asset{Owner: owner, Name: name}
	existed, err := adapter.engine.Get(&asset)
	if err != nil {
		return &asset, err
	}

	if existed {
		err = asset.decryptCredentials()
		if err != nil {
			return nil, err
		}
		return &asset, nil
	} else {
		return nil, nil
	}
}

func GetAsset(id string) (*Asset, error) {
	owner, name := util.GetOwnerAndNameFromId(id)
	return getAsset(owner, name)
}

func GetMaskedAsset(asset *Asset, errs ...error) (*Asset, error) {
	if len(errs) > 0 && errs[0] != nil {
		return nil, errs[0]
	}

	if asset == nil {
		return nil, nil
	}

	if asset.Password != "" {
		asset.Password = "***"
	}
	if asset.PrivateKey != "" {
		asset.PrivateKey = "***"
	}
	if asset.ElevationPassword != "" {
		asset.ElevationPassword = "***"
	}
	return asset, nil
}

func GetMaskedAssets(assets []*Asset, errs ...error) ([]*Asset, error) {
	if len(errs) > 0 && errs[0] != nil {
		return nil, errs[0]
	}

	var err error
	for _, asset := range assets {
		asset, err = GetMaskedAsset(asset)
		if err != nil {
			return nil, err
		}
	}

	return assets, nil
}

// checkKeptSecrets lets an asset keep its saved secrets, and its system accounts theirs,
// only while it points where they were saved for, so that they can't be sent to
// another host by editing the asset.
func (asset *Asset) checkKeptSecrets(saved *Asset, keepPassword bool, keepPrivateKey bool) error {
	targetChanged := saved.Owner != asset.Owner || saved.Protocol != asset.Protocol || saved.Host != asset.Host || saved.Port != asset.Port || saved.NetworkGateway != asset.NetworkGateway
	if (keepPassword && (saved.Password != "" || saved.ElevationPassword != "")) || (keepPrivateKey && saved.PrivateKey != "") {
		if targetChanged || saved.Username != asset.Username {
			return fmt.Errorf("the saved password and private key are only used for the saved host, port, username and network gateway, enter them again for the changed asset")
		}
	}

	if targetChanged {
		count, err := adapter.engine.Where("owner = ? and asset = ? and (password <> '' or private_key <> '')", saved.Owner, saved.Name).Count(&AssetAccount{})
		if err != nil {
			return err
		}
		if count != 0 {
			return fmt.Errorf("the system accounts of the asset keep their saved passwords and private keys only for the saved host, port and network gateway, clear them before pointing the asset elsewhere")
		}
	}
	return nil
}

func UpdateAsset(id string, asset *Asset) (bool, error) {
	owner, name := util.GetOwnerAndNameFromId(id)
	p, err := getAsset(owner, name)
	if err != nil {
		return false, err
	} else if p == nil {
		return false, nil
	}

	if asset.Name != name {
		err = checkAssetName(asset.Name)
		if err != nil {
			return false, err
		}
	}

	err = asset.checkKeptSecrets(p, asset.Password == "***" || asset.ElevationPassword == "***", asset.PrivateKey == "***")
	if err != nil {
		return false, err
	}

	if asset.Password == "***" {
		asset.Password = p.Password
	}
	if asset.PrivateKey == "***" {
		asset.PrivateKey = p.PrivateKey
	}
	if asset.ElevationPassword == "***" {
		asset.ElevationPassword = p.ElevationPassword
	}

	err = asset.normalizeAddress()
	if err != nil {
		return false, err
	}

	err = asset.checkPlatform()
	if err != nil {
		return false, err
	}

	err = asset.checkNetworkGateway()
	if err != nil {
		return false, err
	}

	asset.Nodes, err = checkAssetNodes(asset.Owner, asset.Nodes)
	if err != nil {
		return false, err
	}

	err = asset.encryptCredentials()
	if err != nil {
		return false, err
	}

	affected, err := adapter.engine.ID(core.PK{owner, name}).AllCols().Update(asset)
	if err != nil {
		return false, err
	}

	if affected != 0 && asset.Name != name {
		err = renameAssetAccounts(owner, name, asset.Name)
		if err != nil {
			return false, err
		}
	}

	return affected != 0, nil
}

func AddAsset(asset *Asset) (bool, error) {
	err := checkAssetName(asset.Name)
	if err != nil {
		return false, err
	}

	err = asset.normalizeAddress()
	if err != nil {
		return false, err
	}

	err = asset.checkPlatform()
	if err != nil {
		return false, err
	}

	err = asset.checkNetworkGateway()
	if err != nil {
		return false, err
	}

	asset.Nodes, err = checkAssetNodes(asset.Owner, asset.Nodes)
	if err != nil {
		return false, err
	}

	err = asset.encryptCredentials()
	if err != nil {
		return false, err
	}

	affected, err := adapter.engine.Insert(asset)
	if err != nil {
		return false, err
	}

	return affected != 0, nil
}

func DeleteAsset(asset *Asset) (bool, error) {
	affected, err := adapter.engine.ID(core.PK{asset.Owner, asset.Name}).Delete(&Asset{})
	if err != nil {
		return false, err
	}

	err = deletePatchStatus(asset.Owner, asset.Name)
	if err != nil {
		return false, err
	}

	err = deleteAssetAccounts(asset.Owner, asset.Name)
	if err != nil {
		return false, err
	}

	return affected != 0, nil
}

func UpdateAssetFingerprint(id string, fingerprint string) error {
	owner, name := util.GetOwnerAndNameFromId(id)
	_, err := adapter.engine.ID(core.PK{owner, name}).Cols("fingerprint").Update(&Asset{Fingerprint: fingerprint})
	return err
}

func (asset *Asset) GetId() string {
	return fmt.Sprintf("%s/%s", asset.Owner, asset.Name)
}

func (asset *Asset) checkNetworkGateway() error {
	if asset.NetworkGateway == "" {
		if asset.Protocol == ProtocolDesktop {
			return fmt.Errorf("a Desktop asset needs its Casvisor Desktop device as the network gateway")
		}
		return nil
	}

	gateway, err := getNetworkGateway(asset.Owner, asset.NetworkGateway)
	if err != nil {
		return err
	}
	if gateway == nil {
		return fmt.Errorf("the network gateway: %s does not exist in the organization: %s", asset.NetworkGateway, asset.Owner)
	}
	if asset.Protocol == ProtocolDesktop && !gateway.IsDesktop() {
		return fmt.Errorf("the network gateway: %s of the Desktop asset is not a Casvisor Desktop device", asset.NetworkGateway)
	}
	if asset.Protocol != ProtocolDesktop && gateway.IsDesktop() {
		return fmt.Errorf("the network gateway: %s is a Casvisor Desktop device, only a Desktop asset can use it", asset.NetworkGateway)
	}
	return nil
}
