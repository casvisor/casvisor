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

export function getAgentTokens() {
  return get("/api/get-agent-tokens");
}

export function addAgentToken(token: {displayName: string; assets: string[]; readOnly: boolean; hours: number}) {
  return post("/api/add-agent-token", {}, token);
}

export function revokeAgentToken(id: string) {
  return post("/api/revoke-agent-token", {id});
}
