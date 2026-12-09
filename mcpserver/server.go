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

// Package mcpserver is the MCP server through which AI agents, like Claude Code or Codex, reach
// SSH assets with an agent token, over the Streamable HTTP transport, answering each request
// with plain JSON and keeping no state between requests.
package mcpserver

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"slices"
	"strings"

	beecontext "github.com/beego/beego/context"
	"github.com/beego/beego/logs"
	"github.com/casvisor/casvisor/conf"
	"github.com/casvisor/casvisor/object"
	"github.com/casvisor/casvisor/util"
)

const Path = "/api/mcp"

const maxBodySize = object.AgentWriteLimit*2 + 64*1024

var supportedVersions = []string{"2025-11-25", "2025-06-18", "2025-03-26", "2024-11-05"}

const instructions = `Casvisor is the bastion host your organization reaches its servers through. Call list_assets first to see the servers you may reach, then exec, read_file and write_file on them by name.
Every command and file change is checked against the rules of the administrators and recorded. Some need the approval of an administrator: the tool then tells you it is waiting, and you call it again with exactly the same arguments a minute or two later. A blocked or rejected action must not be done another way: tell the user instead.`

type rpcRequest struct {
	JsonRpc string          `json:"jsonrpc"`
	Id      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type rpcResponse struct {
	JsonRpc string          `json:"jsonrpc"`
	Id      json.RawMessage `json:"id"`
	Result  interface{}     `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

func Filter(ctx *beecontext.Context) {
	if ctx.Request.URL.Path != Path && ctx.Request.URL.Path != Path+"/" {
		return
	}

	serve(ctx.ResponseWriter.ResponseWriter, ctx.Request)
	ctx.ResponseWriter.Started = true
}

func writeJson(w http.ResponseWriter, code int, v interface{}) {
	data, _ := json.Marshal(v)
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	_, _ = w.Write(data)
}

func writeHttpError(w http.ResponseWriter, code int, message string) {
	writeJson(w, code, rpcResponse{JsonRpc: "2.0", Id: json.RawMessage("null"), Error: &rpcError{Code: -32000, Message: message}})
}

func getBearerToken(r *http.Request) string {
	scheme, token, ok := strings.Cut(r.Header.Get("Authorization"), " ")
	if !ok || !strings.EqualFold(scheme, "Bearer") {
		return ""
	}
	return strings.TrimSpace(token)
}

func serve(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		writeHttpError(w, http.StatusMethodNotAllowed, "the MCP server of Casvisor takes POST requests only")
		return
	}
	// browsers may not call the MCP server from other websites
	if !util.IsAllowedOrigin(r, conf.GetConfigAllowedOrigins()) {
		writeHttpError(w, http.StatusForbidden, "the origin is not allowed")
		return
	}
	if r.Header.Get("Content-Encoding") != "" {
		writeHttpError(w, http.StatusUnsupportedMediaType, "compressed request bodies are not supported")
		return
	}

	token, err := object.GetAgentTokenByValue(getBearerToken(r))
	if err != nil {
		writeHttpError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if token == nil {
		w.Header().Set("WWW-Authenticate", `Bearer realm="casvisor", error="invalid_token"`)
		writeHttpError(w, http.StatusUnauthorized, "a valid agent token is required in the Authorization header, create one on the Agent tokens page of Casvisor")
		return
	}
	caller, err := object.NewAgentCaller(token, util.GetClientIp(r), r.UserAgent(), util.GetRequestScheme(r)+"://"+r.Host)
	if err != nil {
		writeHttpError(w, http.StatusForbidden, err.Error())
		return
	}

	body, err := io.ReadAll(io.LimitReader(r.Body, maxBodySize+1))
	if err != nil {
		writeHttpError(w, http.StatusBadRequest, err.Error())
		return
	}
	if len(body) > maxBodySize {
		writeHttpError(w, http.StatusRequestEntityTooLarge, "the request is too large")
		return
	}

	body = bytes.TrimSpace(body)
	if len(body) != 0 && body[0] == '[' {
		var requests []rpcRequest
		err = json.Unmarshal(body, &requests)
		if err != nil {
			writeJson(w, http.StatusOK, rpcResponse{JsonRpc: "2.0", Id: json.RawMessage("null"), Error: &rpcError{Code: -32700, Message: "parse error"}})
			return
		}
		responses := []*rpcResponse{}
		for i := range requests {
			if res := handle(caller, &requests[i]); res != nil {
				responses = append(responses, res)
			}
		}
		if len(responses) == 0 {
			w.WriteHeader(http.StatusAccepted)
			return
		}
		writeJson(w, http.StatusOK, responses)
		return
	}

	var req rpcRequest
	err = json.Unmarshal(body, &req)
	if err != nil {
		writeJson(w, http.StatusOK, rpcResponse{JsonRpc: "2.0", Id: json.RawMessage("null"), Error: &rpcError{Code: -32700, Message: "parse error"}})
		return
	}
	res := handle(caller, &req)
	if res == nil {
		w.WriteHeader(http.StatusAccepted)
		return
	}
	writeJson(w, http.StatusOK, res)
}

// handle answers a request, or returns nil for a notification or a response, which get no answer.
func handle(caller *object.AgentCaller, req *rpcRequest) *rpcResponse {
	if len(req.Id) == 0 || string(req.Id) == "null" || req.Method == "" {
		return nil
	}

	res := &rpcResponse{JsonRpc: "2.0", Id: req.Id}
	switch req.Method {
	case "initialize":
		var params struct {
			ProtocolVersion string `json:"protocolVersion"`
		}
		_ = json.Unmarshal(req.Params, &params)
		version := supportedVersions[0]
		if slices.Contains(supportedVersions, params.ProtocolVersion) {
			version = params.ProtocolVersion
		}
		res.Result = map[string]interface{}{
			"protocolVersion": version,
			"capabilities":    map[string]interface{}{"tools": map[string]interface{}{"listChanged": false}},
			"serverInfo":      map[string]interface{}{"name": "casvisor", "title": "Casvisor", "version": "1.0.0"},
			"instructions":    instructions,
		}
	case "ping":
		res.Result = map[string]interface{}{}
	case "tools/list":
		res.Result = map[string]interface{}{"tools": tools}
	case "tools/call":
		var params struct {
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
		}
		err := json.Unmarshal(req.Params, &params)
		if err != nil {
			res.Error = &rpcError{Code: -32602, Message: "invalid params: " + err.Error()}
			return res
		}
		result, err := callTool(caller, params.Name, params.Arguments)
		if err != nil {
			logs.Error("the tool: %s of the MCP server failed: %s", params.Name, err.Error())
			result = &object.AgentResult{Text: "Casvisor failed: " + err.Error(), IsError: true}
		}
		if result == nil {
			res.Error = &rpcError{Code: -32602, Message: "unknown tool: " + params.Name}
			return res
		}
		res.Result = map[string]interface{}{
			"content": []map[string]interface{}{{"type": "text", "text": result.Text}},
			"isError": result.IsError,
		}
	default:
		res.Error = &rpcError{Code: -32601, Message: "method not found: " + req.Method}
	}
	return res
}
