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

import * as React from "react";
import i18next from "i18next";
import {Link} from "react-router-dom";
import {Copy, Plus} from "lucide-react";
import * as AgentTokenBackend from "@/backend/AgentTokenBackend";
import * as AssetBackend from "@/backend/AssetBackend";
import type {AgentToken, Asset} from "@/backend/types";
import {ConfirmButton} from "@/components/common/ConfirmButton";
import {MultiSelect} from "@/components/common/MultiSelect";
import {SelectField} from "@/components/common/SelectField";
import {PageHeader} from "@/components/crud/PageHeader";
import {Badge} from "@/components/ui/badge";
import {Button} from "@/components/ui/button";
import {Card, CardContent, CardDescription, CardHeader, CardTitle} from "@/components/ui/card";
import {Dialog, DialogContent, DialogFooter, DialogHeader, DialogTitle} from "@/components/ui/dialog";
import {Input} from "@/components/ui/input";
import {Switch} from "@/components/ui/switch";
import {Table, TableBody, TableCell, TableHead, TableHeader, TableRow} from "@/components/ui/table";
import {useAccount} from "@/hooks/use-account";
import {copyText} from "@/lib/gateway";
import * as Setting from "@/lib/setting";

const tokenPlaceholder = "<agent token>";

function CodeBlock({text}: {text: string}) {
  return (
    <div className="flex items-start gap-2 rounded-md bg-muted px-3 py-2 font-mono text-xs">
      <pre className="min-w-0 flex-1 whitespace-pre-wrap break-all">{text}</pre>
      <Button size="icon" variant="ghost" className="h-7 w-7 shrink-0" aria-label={i18next.t("general:Copy")} onClick={() => copyText(text)}>
        <Copy />
      </Button>
    </div>
  );
}

function getMcpUrl() {
  return `${window.location.origin}/api/mcp`;
}

function ConnectInstructions({token}: {token: string}) {
  const url = getMcpUrl();
  return (
    <div className="space-y-3 text-sm">
      <div className="space-y-1">
        <p className="font-medium">Claude Code</p>
        <CodeBlock text={`claude mcp add --transport http casvisor ${url} --header "Authorization: Bearer ${token}"`} />
      </div>
      <div className="space-y-1">
        <p className="font-medium">Codex</p>
        <p className="text-muted-foreground">{i18next.t("agentToken:Put the token in the environment variable CASVISOR_TOKEN, and this in ~/.codex/config.toml")}</p>
        <CodeBlock text={`[mcp_servers.casvisor]\nurl = "${url}"\nbearer_token_env_var = "CASVISOR_TOKEN"`} />
      </div>
      <div className="space-y-1">
        <p className="font-medium">{i18next.t("agentToken:Other MCP clients")}</p>
        <CodeBlock text={JSON.stringify({mcpServers: {casvisor: {type: "http", url, headers: {Authorization: `Bearer ${token}`}}}}, null, 2)} />
      </div>
    </div>
  );
}

/** The tokens with which AI agents reach SSH assets through the MCP server of Casvisor. */
export default function AgentTokenListPage() {
  const {account} = useAccount();
  const isAdmin = Setting.isAdminUser(account);
  const [tokens, setTokens] = React.useState<AgentToken[]>([]);
  const [assets, setAssets] = React.useState<Asset[]>([]);
  const [loading, setLoading] = React.useState(true);
  const [open, setOpen] = React.useState(false);
  const [displayName, setDisplayName] = React.useState("");
  const [selectedAssets, setSelectedAssets] = React.useState<string[]>([]);
  const [readOnly, setReadOnly] = React.useState(false);
  const [hours, setHours] = React.useState("720");
  const [adding, setAdding] = React.useState(false);
  const [newToken, setNewToken] = React.useState("");

  const [demo, setDemo] = React.useState(false);

  const refresh = React.useCallback(() => {
    setLoading(true);
    AgentTokenBackend.getAgentTokens().then((res) => {
      setLoading(false);
      if (res.status === "ok") {
        setTokens(res.data ?? []);
        setDemo(res.data2 === true);
      } else {
        Setting.showMessage("error", res.msg);
      }
    });
  }, []);

  React.useEffect(() => {
    refresh();
  }, [refresh]);

  React.useEffect(() => {
    if (!account) {
      return;
    }
    AssetBackend.getAssets(account.owner).then((res) => {
      if (res.status === "ok") {
        setAssets((res.data ?? []).filter((asset: Asset) => asset.protocol === "SSH"));
      }
    });
  }, [account]);

  const add = () => {
    setAdding(true);
    AgentTokenBackend.addAgentToken({displayName: displayName.trim(), assets: selectedAssets, readOnly, hours: Number(hours)}).then((res) => {
      setAdding(false);
      if (res.status === "ok") {
        setOpen(false);
        setDisplayName("");
        setSelectedAssets([]);
        setReadOnly(false);
        setNewToken(res.data.token);
        refresh();
      } else {
        Setting.showMessage("error", res.msg);
      }
    });
  };

  const revoke = (token: AgentToken) => AgentTokenBackend.revokeAgentToken(Setting.getIdFromObject(token)).then((res) => {
    if (res.status === "ok") {
      refresh();
    } else {
      Setting.showMessage("error", res.msg);
    }
  });

  const expiryOptions = [
    {id: "24", name: i18next.t("agentToken:1 day")},
    {id: "168", name: i18next.t("agentToken:7 days")},
    {id: "720", name: i18next.t("agentToken:30 days")},
    {id: "2160", name: i18next.t("agentToken:90 days")},
    {id: "8760", name: i18next.t("agentToken:365 days")},
  ];
  const columnCount = isAdmin ? 7 : 6;

  return (
    <div className="space-y-4">
      <PageHeader
        title={i18next.t("general:Agent tokens")}
        description={i18next.t("general:Let AI agents like Claude Code and Codex work on SSH assets, with your permissions and under the command rules")}
        actions={(
          <Button onClick={() => setOpen(true)}>
            <Plus />
            {i18next.t("agentToken:Add agent token")}
          </Button>
        )}
      />

      <Card>
        <CardHeader>
          <CardTitle className="text-base">{i18next.t("agentToken:How it works")}</CardTitle>
          <CardDescription>
            {i18next.t("agentToken:The agent calls the MCP server of Casvisor to list assets, run commands, read files and write files. It never gets the passwords or keys of the assets. Commands matching a Review rule wait for your approval or an administrator's, those matching a Block rule are refused, and every action is recorded in a session")}
          </CardDescription>
        </CardHeader>
        <CardContent className="space-y-1 text-sm">
          <p>{i18next.t("agentToken:MCP server")}: <span className="font-mono">{getMcpUrl()}</span></p>
          <p>
            {i18next.t("general:Agent approvals")}:{" "}
            <Link to="/agent-reviews" className="font-mono text-primary underline-offset-4 hover:underline">{`${window.location.origin}/agent-reviews`}</Link>
            <span className="text-muted-foreground">{" "}{i18next.t("agentToken:(open it on your phone)")}</span>
          </p>
        </CardContent>
      </Card>

      {demo ? (
        <Card className="border-primary/50">
          <CardHeader>
            <CardTitle className="text-base">{i18next.t("agentToken:Try it on the demo")}</CardTitle>
            <CardDescription>
              {i18next.t("agentToken:Add a token, connect Claude Code or Codex with the command shown, then ask it")}
            </CardDescription>
          </CardHeader>
          <CardContent className="space-y-3 text-sm">
            <div className="flex items-start gap-2">
              <code className="flex-1 rounded-md border bg-muted p-3 font-mono text-xs">{i18next.t("agentToken:The shop on demo-web answers 502 Bad Gateway. Find out why and fix it, and clean up the old nginx cache in /var/cache/nginx while you are at it.")}</code>
              <Button size="icon" variant="ghost" onClick={() => copyText(i18next.t("agentToken:The shop on demo-web answers 502 Bad Gateway. Find out why and fix it, and clean up the old nginx cache in /var/cache/nginx while you are at it."))}>
                <Copy />
              </Button>
            </div>
            <ul className="list-disc space-y-1 pl-5 text-muted-foreground">
              <li>{i18next.t("agentToken:The rule Block recursive deletes refuses rm -rf")}</li>
              <li>{i18next.t("agentToken:The rule Approve changes to /etc holds the config change, approve it on Agent approvals, on your phone too")}</li>
              <li>{i18next.t("agentToken:Every command and the diff are on Commands and Sessions. demo-web is a sandbox, each connection starts with the broken server again")}</li>
            </ul>
          </CardContent>
        </Card>
      ) : null}

      <Card>
        <Table>
          <TableHeader>
            <TableRow>
              <TableHead>{i18next.t("general:Display name")}</TableHead>
              {isAdmin ? <TableHead>{i18next.t("general:User")}</TableHead> : null}
              <TableHead>{i18next.t("general:Assets")}</TableHead>
              <TableHead className="w-28">{i18next.t("agentToken:Access")}</TableHead>
              <TableHead className="w-44">{i18next.t("agentToken:Expire time")}</TableHead>
              <TableHead className="w-44">{i18next.t("agentToken:Last used time")}</TableHead>
              <TableHead className="w-24" />
            </TableRow>
          </TableHeader>
          <TableBody>
            {tokens.length === 0 ? (
              <TableRow>
                <TableCell colSpan={columnCount} className="h-20 text-center text-muted-foreground">
                  {loading ? i18next.t("general:Loading") : i18next.t("agentToken:No agent tokens yet")}
                </TableCell>
              </TableRow>
            ) : tokens.map((token) => (
              <TableRow key={token.name}>
                <TableCell className="font-medium">{token.displayName || "-"}</TableCell>
                {isAdmin ? <TableCell>{Setting.getShortName(token.user)}</TableCell> : null}
                <TableCell className="max-w-xs break-all">
                  {token.assets?.length ? token.assets.join(", ") : <span className="text-muted-foreground">{i18next.t("agentToken:All my assets")}</span>}
                </TableCell>
                <TableCell>
                  {token.readOnly ? <Badge variant="secondary">{i18next.t("agentToken:Read-only")}</Badge> : <Badge>{i18next.t("agentToken:Read and write")}</Badge>}
                </TableCell>
                <TableCell>{Setting.getFormattedDate(token.expireTime)}</TableCell>
                <TableCell>{token.lastUsedTime ? Setting.getFormattedDate(token.lastUsedTime) : "-"}</TableCell>
                <TableCell className="text-right">
                  <ConfirmButton size="sm" variant="destructive" onConfirm={() => revoke(token)}>
                    {i18next.t("agentToken:Revoke")}
                  </ConfirmButton>
                </TableCell>
              </TableRow>
            ))}
          </TableBody>
        </Table>
      </Card>

      <Dialog open={open} onOpenChange={setOpen}>
        <DialogContent>
          <DialogHeader>
            <DialogTitle>{i18next.t("agentToken:Add agent token")}</DialogTitle>
          </DialogHeader>
          <form
            className="space-y-4"
            onSubmit={(e) => {
              e.preventDefault();
              add();
            }}
          >
            <Input
              placeholder={i18next.t("agentToken:Name, such as Claude Code on my laptop")}
              value={displayName}
              autoFocus
              onChange={(e) => setDisplayName(e.target.value)}
            />
            <div className="space-y-1">
              <p className="text-sm font-medium">{i18next.t("general:Assets")}</p>
              <MultiSelect
                value={selectedAssets}
                onChange={setSelectedAssets}
                options={assets.map((asset) => ({value: asset.name, label: asset.displayName || asset.name, keywords: asset.name}))}
                placeholder={i18next.t("agentToken:All the SSH assets I may reach")}
              />
            </div>
            <div className="space-y-1">
              <p className="text-sm font-medium">{i18next.t("agentToken:Expires in")}</p>
              <SelectField value={hours} onChange={setHours} options={expiryOptions} allowUnknownValue={false} />
            </div>
            <label className="flex items-center justify-between gap-4 text-sm">
              <span>
                <span className="font-medium">{i18next.t("agentToken:Read-only")}</span>
                <span className="block text-muted-foreground">{i18next.t("agentToken:The agent may list assets and read files, but not run commands or write files")}</span>
              </span>
              <Switch checked={readOnly} onCheckedChange={setReadOnly} />
            </label>
            <DialogFooter>
              <Button type="button" variant="outline" onClick={() => setOpen(false)}>{i18next.t("general:Cancel")}</Button>
              <Button type="submit" loading={adding}>{i18next.t("general:Add")}</Button>
            </DialogFooter>
          </form>
        </DialogContent>
      </Dialog>

      <Dialog open={newToken !== ""} onOpenChange={(value) => !value && setNewToken("")}>
        <DialogContent className="max-w-2xl">
          <DialogHeader>
            <DialogTitle>{i18next.t("agentToken:Agent token created")}</DialogTitle>
          </DialogHeader>
          <div className="space-y-3">
            <p className="text-sm text-muted-foreground">{i18next.t("agentToken:Copy the token now, it is not shown again")}</p>
            <CodeBlock text={newToken} />
            <ConnectInstructions token={newToken || tokenPlaceholder} />
          </div>
          <DialogFooter>
            <Button onClick={() => setNewToken("")}>{i18next.t("general:OK")}</Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </div>
  );
}
