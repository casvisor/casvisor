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
import {Link, useSearchParams} from "react-router-dom";
import {Play} from "lucide-react";
import * as CommandBackend from "@/backend/CommandBackend";
import type {Command} from "@/backend/types";
import {CrudListPage} from "@/components/crud/CrudListPage";
import {ExportButton} from "@/components/crud/ExportButton";
import {dateColumn, textColumn} from "@/components/crud/columns";
import type {ColumnDef, TableQuery} from "@/components/crud/types";
import {useAccount} from "@/hooks/use-account";
import {BrowserProtocol, isDatabaseProtocol, WebProtocol} from "@/lib/asset";
import * as Setting from "@/lib/setting";
import {CommandActionBadge} from "@/pages/CommandRuleListPage";

function getReplayUrl(command: Command) {
  const [owner, name] = Setting.splitId(command.session);
  return `/sessions/${Setting.getIdPath(owner, name)}/replay?at=${encodeURIComponent(command.createdTime)}`;
}

/** The commands run in SSH sessions and the statements run in database sessions;
 *  /commands?session=<owner>/<name> shows one session's. */
export default function CommandListPage() {
  const {account} = useAccount();
  const owner = Setting.getRequestOrganization(account);
  const [searchParams] = useSearchParams();
  const session = searchParams.get("session") ?? "";

  const fetchCommands = React.useCallback(
    (query: TableQuery) =>
      CommandBackend.getCommands(owner, {
        page: query.page,
        pageSize: query.pageSize,
        field: query.searchedColumn,
        value: query.searchText,
        sortField: query.sortField,
        sortOrder: query.sortOrder,
      }),
    [owner],
  );

  const columns: ColumnDef<Command>[] = [
    dateColumn<Command>("createdTime", i18next.t("general:Time")),
    {
      dataIndex: "text",
      title: i18next.t("command:Command"),
      width: 360,
      searchable: true,
      render: (value) => <code className="line-clamp-6 whitespace-pre-wrap break-all font-mono text-xs" title={value}>{value}</code>,
    },
    {
      dataIndex: "action",
      title: i18next.t("command:Action"),
      width: 100,
      render: (value) => <CommandActionBadge action={value} />,
    },
    {
      dataIndex: "rowCount",
      title: i18next.t("database:Result"),
      width: 160,
      render: (_value, command) => {
        if (command.protocol === WebProtocol || command.protocol === BrowserProtocol) {
          const status = command.action === "Block" || !command.statusCode ? "" : `HTTP ${command.statusCode}`;
          if (command.error) {
            const text = status ? `${status}, ${command.error}` : command.error;
            return <span className="line-clamp-2 break-all text-xs text-destructive" title={text}>{text}</span>;
          }
          return <span className={`text-xs tabular-nums ${(command.statusCode ?? 0) >= 400 ? "text-amber-600" : ""}`}>{status}</span>;
        }
        if (!isDatabaseProtocol(command.protocol) || command.action === "Block") {
          return command.error ? <span className="line-clamp-2 break-all text-xs text-destructive" title={command.error}>{command.error}</span> : null;
        }
        if (command.error) {
          return <span className="line-clamp-2 break-all text-xs text-destructive" title={command.error}>{command.error}</span>;
        }
        return <span className="text-xs tabular-nums">{i18next.t("database:{{n}} row(s)", {n: command.rowCount ?? 0})}</span>;
      },
    },
    textColumn<Command>({dataIndex: "user", title: i18next.t("general:User"), width: 150, searchable: true}),
    textColumn<Command>({dataIndex: "operator", title: i18next.t("command:Operator"), width: 150, searchable: true}),
    {
      dataIndex: "asset",
      title: i18next.t("general:Asset"),
      width: 170,
      searchable: true,
      render: (value) => (
        <Link to={`/assets/${Setting.getIdPath(value)}`} className="underline-offset-4 hover:underline">{value}</Link>
      ),
    },
    {
      dataIndex: "rule",
      title: i18next.t("command:Rule"),
      width: 170,
      render: (value) => (value ? (
        <Link to={`/command-rules/${Setting.getIdPath(value)}`} className="underline-offset-4 hover:underline">{Setting.getShortName(value)}</Link>
      ) : null),
    },
    {
      dataIndex: "reviewer",
      title: i18next.t("command:Reviewer"),
      width: 120,
      render: (value) => (value ? Setting.getShortName(value) : null),
    },
    textColumn<Command>({dataIndex: "clientIp", title: i18next.t("general:Client IP"), width: 140, searchable: true}),
    {
      dataIndex: "session",
      title: i18next.t("general:Session"),
      width: 120,
      searchable: true,
      render: (value, command) => {
        const label = Setting.getShortName(value).slice(0, 8);
        const replayUrl = value?.includes("/") ? getReplayUrl(command) : "";
        return replayUrl ? (
          <Link to={replayUrl} target="_blank" rel="noreferrer" title={i18next.t("session:Jump to replay")} className="inline-flex items-center gap-1 font-mono text-xs text-primary underline-offset-4 hover:underline">
            <Play className="h-3 w-3 shrink-0" />
            {label}
          </Link>
        ) : (
          <span className="font-mono text-xs text-muted-foreground">{label}</span>
        );
      },
    },
  ];

  return (
    <CrudListPage<Command>
      key={session}
      title={i18next.t("general:Commands")}
      description={i18next.t("general:Commands run in SSH sessions and SQL run in database sessions")}
      columns={columns}
      fetch={fetchCommands}
      deps={[owner]}
      tableId="/commands"
      initialQuery={session ? {searchedColumn: "session", searchText: session} : undefined}
      showActionColumn={false}
      toolbar={({query}) => <ExportButton path="/api/export-commands" owner={owner} query={query} />}
    />
  );
}
