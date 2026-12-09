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

package controllers

import (
	"encoding/json"
	"fmt"

	"github.com/beego/beego/utils/pagination"
	"github.com/casvisor/casvisor/object"
	"github.com/casvisor/casvisor/util"
)

// GetAssets
// @Title GetAssets
// @Tag Asset API
// @Description get all assets
// @Param   pageSize     query    string  true        "The size of each page"
// @Param   p     query    string  true        "The number of the page"
// @Param   node     query    string  false        "Only the assets in this node or below it, @none for the assets in no node"
// @Param   keyword     query    string  false        "Only the assets with every word of it in their name, display name, host, description, tag, platform, protocol or username"
// @Success 200 {object} object.Asset The Response object
// @router /get-assets [get]
func (c *ApiController) GetAssets() {
	owner := c.Input().Get("owner")
	limit := c.Input().Get("pageSize")
	page := c.Input().Get("p")
	field := c.Input().Get("field")
	value := c.Input().Get("value")
	sortField := c.Input().Get("sortField")
	sortOrder := c.Input().Get("sortOrder")
	node := c.Input().Get("node")
	keyword := c.Input().Get("keyword")

	if !c.isAdmin() {
		c.getAllowedAssets(limit, page, node, field, value, keyword, sortField, sortOrder)
		return
	}

	if node != "" || keyword != "" {
		assets, err := object.GetMaskedAssets(object.GetFilteredAssets(owner, node, field, value, keyword, sortField, sortOrder))
		if err != nil {
			c.ResponseError(err.Error())
			return
		}
		c.responseAssetPage(assets, limit, page)
		return
	}

	if limit == "" || page == "" {
		assets, err := object.GetMaskedAssets(object.GetAssets(owner))
		if err != nil {
			c.ResponseError(err.Error())
			return
		}

		if !c.fillAssetAccounts(assets) {
			return
		}
		c.ResponseOk(assets)
	} else {
		limit := util.ParseInt(limit)
		count, err := object.GetAssetCount(owner, field, value)
		if err != nil {
			c.ResponseError(err.Error())
			return
		}

		paginator := pagination.SetPaginator(c.Ctx, limit, count)
		assets, err := object.GetMaskedAssets(object.GetPaginationAssets(owner, paginator.Offset(), limit, field, value, sortField, sortOrder))
		if err != nil {
			c.ResponseError(err.Error())
			return
		}

		if !c.fillAssetAccounts(assets) {
			return
		}

		c.ResponseOk(assets, paginator.Nums())
	}
}

func (c *ApiController) getAllowedAssets(limit, page, node, field, value, keyword, sortField, sortOrder string) {
	user := c.GetSessionUser()
	assets, err := object.GetFilteredAssets(user.Owner, node, field, value, keyword, sortField, sortOrder)
	if err != nil {
		c.ResponseError(err.Error())
		return
	}

	assets, err = object.GetMaskedAssets(object.FilterAllowedAssets(user, assets, c.getAuthzClientIp()))
	if err != nil {
		c.ResponseError(err.Error())
		return
	}

	c.responseAssetPage(assets, limit, page)
}

func (c *ApiController) responseAssetPage(assets []*object.Asset, limit string, page string) {
	if limit == "" || page == "" {
		if !c.fillAssetAccounts(assets) {
			return
		}
		c.ResponseOk(assets)
		return
	}

	paginator := pagination.SetPaginator(c.Ctx, util.ParseInt(limit), int64(len(assets)))
	start := min(paginator.Offset(), len(assets))
	end := min(start+util.ParseInt(limit), len(assets))
	if !c.fillAssetAccounts(assets[start:end]) {
		return
	}
	c.ResponseOk(assets[start:end], paginator.Nums())
}

// fillAssetAccounts lists the accounts the user may connect to each asset as.
func (c *ApiController) fillAssetAccounts(assets []*object.Asset) bool {
	user := c.GetSessionUser()
	for _, asset := range assets {
		accounts, err := object.GetAllowedAccounts(user, asset, c.getAuthzClientIp())
		if err != nil {
			c.ResponseError(err.Error())
			return false
		}
		asset.Accounts = accounts
	}
	return true
}

// GetAsset
// @Title GetAsset
// @Tag Asset API
// @Description get asset
// @Param   id     query    string  true        "The id ( owner/name ) of the asset"
// @Success 200 {object} object.Asset The Response object
// @router /get-asset [get]
func (c *ApiController) GetAsset() {
	id := c.Input().Get("id")

	asset, err := object.GetMaskedAsset(object.GetAsset(id))
	if err != nil {
		c.ResponseError(err.Error())
		return
	}

	if asset != nil && !c.isAdmin() {
		actions, err := object.GetAssetActions(c.GetSessionUser(), asset, c.getAuthzClientIp())
		if err != nil {
			c.ResponseError(err.Error())
			return
		}
		if len(actions) == 0 {
			c.ResponseError(fmt.Sprintf("you have no permission to access the asset: %s", id))
			return
		}
	}

	if asset != nil && !c.fillAssetAccounts([]*object.Asset{asset}) {
		return
	}
	c.ResponseOk(asset)
}

// UpdateAsset
// @Title UpdateAsset
// @Tag Asset API
// @Description update asset
// @Param   id     query    string  true        "The id ( owner/name ) of the asset"
// @Param   body    body   object.Asset  true        "The details of the asset"
// @Success 200 {object} controllers.Response The Response object
// @router /update-asset [post]
func (c *ApiController) UpdateAsset() {
	id := c.Input().Get("id")

	var asset object.Asset
	err := json.Unmarshal(c.Ctx.Input.RequestBody, &asset)
	if err != nil {
		c.ResponseError(err.Error())
		return
	}

	if !c.checkOwner(asset.Owner) {
		return
	}

	affected, err := object.UpdateAsset(id, &asset)
	if err == nil {
		go object.CheckLiveSessions()
	}
	c.Data["json"] = wrapActionResponse(affected, err)
	c.ServeJSON()
}

// AddAsset
// @Title AddAsset
// @Tag Asset API
// @Description add a asset
// @Param   body    body   object.Asset  true        "The details of the asset"
// @Success 200 {object} controllers.Response The Response object
// @router /add-asset [post]
func (c *ApiController) AddAsset() {
	var asset object.Asset
	err := json.Unmarshal(c.Ctx.Input.RequestBody, &asset)
	if err != nil {
		c.ResponseError(err.Error())
		return
	}

	if !c.checkOwner(asset.Owner) {
		return
	}

	c.Data["json"] = wrapActionResponse(object.AddAsset(&asset))
	c.ServeJSON()
}

// DeleteAsset
// @Title DeleteAsset
// @Tag Asset API
// @Description delete a asset
// @Param   body    body   object.Asset  true        "The details of the asset"
// @Success 200 {object} controllers.Response The Response object
// @router /delete-asset [post]
func (c *ApiController) DeleteAsset() {
	var asset object.Asset
	err := json.Unmarshal(c.Ctx.Input.RequestBody, &asset)
	if err != nil {
		c.ResponseError(err.Error())
		return
	}
	if !c.checkOwner(asset.Owner) {
		return
	}

	affected, err := object.DeleteAsset(&asset)
	if err == nil {
		go object.CheckLiveSessions()
	}
	c.Data["json"] = wrapActionResponse(affected, err)
	c.ServeJSON()
}

// TestAsset
// @Title TestAsset
// @Tag Asset API
// @Description connect to an asset as it is on the edit page without saving anything, returning the latency, the server version and a host key seen for the first time
// @Param   id     query    string  false       "The id ( owner/name ) of the saved asset whose password and private key are used when masked"
// @Param   body    body   object.Asset  true        "The details of the asset"
// @Success 200 {object} object.AssetProbeResult The Response object
// @router /test-asset [post]
func (c *ApiController) TestAsset() {
	var asset object.Asset
	err := json.Unmarshal(c.Ctx.Input.RequestBody, &asset)
	if err != nil {
		c.ResponseError(err.Error())
		return
	}
	if !c.checkOwner(asset.Owner) {
		return
	}

	id := c.Input().Get("id")
	if id != "" {
		owner, _ := util.GetOwnerAndNameFromIdNoCheck(id)
		if !c.checkOwner(owner) {
			return
		}
	}

	res, err := object.ProbeAsset(id, &asset)
	if err != nil {
		c.ResponseError(err.Error())
		return
	}
	c.ResponseOk(res)
}
