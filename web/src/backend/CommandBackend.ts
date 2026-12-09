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

import {get, listQuery, post, type ListParams} from "@/backend/request";

export const CommandActions = ["Block", "Review", "Alert"];

export const CommandReviewStatuses = ["Pending", "Approved", "Used", "Rejected", "Canceled", "Expired"];

export function getCommandRules(owner: string, params: ListParams = {}) {
  return get("/api/get-command-rules", listQuery(owner, params));
}

export function getCommandRule(owner: string, name: string) {
  return get("/api/get-command-rule", {id: `${owner}/${name}`});
}

export function updateCommandRule(owner: string, name: string, rule: any) {
  return post("/api/update-command-rule", {id: `${owner}/${name}`}, rule);
}

export function addCommandRule(rule: any) {
  return post("/api/add-command-rule", {}, rule);
}

export function deleteCommandRule(rule: any) {
  return post("/api/delete-command-rule", {}, rule);
}

export function getCommands(owner: string, params: ListParams = {}) {
  return get("/api/get-commands", listQuery(owner, params));
}

export function getCommandReviews(owner: string, status: string, params: ListParams = {}) {
  return get("/api/get-command-reviews", {...listQuery(owner, params), status});
}

export function reviewCommand(id: string, approve: boolean, comment: string) {
  return post("/api/review-command", {}, {id, approve, comment});
}

export function getAgentReviews() {
  return get("/api/get-agent-reviews");
}

export function reviewAgentCommand(id: string, approve: boolean, comment: string) {
  return post("/api/review-agent-command", {}, {id, approve, comment});
}
