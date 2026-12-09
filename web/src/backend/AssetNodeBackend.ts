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

import {get, post} from "@/backend/request";

/** data is the nodes with their asset counts, data2 is {total, unassigned}. */
export function getAssetNodes(owner: string) {
  return get("/api/get-asset-nodes", {owner});
}

export function addAssetNode(node: any) {
  return post("/api/add-asset-node", {}, node);
}

export function updateAssetNode(owner: string, name: string, node: any) {
  return post("/api/update-asset-node", {id: `${owner}/${name}`}, node);
}

/** Puts the child nodes of the parent, or the top-level nodes when it is "", in this order. */
export function sortAssetNodes(owner: string, parent: string, nodes: string[]) {
  return post("/api/sort-asset-nodes", {}, {owner, parent, nodes});
}

export function deleteAssetNode(node: any) {
  return post("/api/delete-asset-node", {}, node);
}
