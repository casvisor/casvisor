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
import * as CommandBackend from "@/backend/CommandBackend";
import type {CommandReview} from "@/backend/types";
import {Loading} from "@/components/common/Loading";
import {PageHeader} from "@/components/crud/PageHeader";
import {Button} from "@/components/ui/button";
import {Card, CardContent, CardDescription, CardHeader, CardTitle} from "@/components/ui/card";
import {Textarea} from "@/components/ui/textarea";
import {cn} from "@/lib/utils";
import * as Setting from "@/lib/setting";
import {CommandReviewStatusBadge} from "@/pages/CommandReviewListPage";

const refreshInterval = 5000;

// The text of a file change is a sftp put line followed by a unified diff.
function ReviewText({text}: {text: string}) {
  return (
    <pre className="max-h-[60vh] overflow-auto whitespace-pre-wrap break-all rounded-md border bg-muted p-3 font-mono text-xs leading-5">
      {text.split("\n").map((line, index) => (
        <div
          key={index}
          className={cn(
            line.startsWith("+") && !line.startsWith("+++") && "bg-green-500/15 text-green-700 dark:text-green-400",
            line.startsWith("-") && !line.startsWith("---") && "bg-red-500/15 text-red-700 dark:text-red-400",
            line.startsWith("@@") && "text-muted-foreground",
          )}
        >
          {line || " "}
        </div>
      ))}
    </pre>
  );
}

function PendingReview({review, onDone}: {review: CommandReview; onDone: () => void}) {
  const [comment, setComment] = React.useState("");
  const [saving, setSaving] = React.useState<"approve" | "reject" | "">("");

  const decide = async(approve: boolean) => {
    setSaving(approve ? "approve" : "reject");
    try {
      const res = await CommandBackend.reviewAgentCommand(`${review.owner}/${review.name}`, approve, comment);
      if (res.status === "ok") {
        Setting.showMessage("success", approve ? i18next.t("command:The command has been approved") : i18next.t("command:The command has been rejected"));
        onDone();
      } else {
        Setting.showMessage("error", res.msg);
      }
    } finally {
      setSaving("");
    }
  };

  return (
    <Card className="border-amber-500/60">
      <CardHeader className="gap-1">
        <div className="flex items-center justify-between gap-2">
          <CardTitle className="truncate text-base">{review.asset ? Setting.getShortName(review.asset) : ""}</CardTitle>
          <CommandReviewStatusBadge status={review.status} />
        </div>
        <CardDescription>
          {[Setting.getFormattedDate(review.createdTime), review.rule ? Setting.getShortName(review.rule) : ""].filter(Boolean).join(", ")}
        </CardDescription>
      </CardHeader>
      <CardContent className="flex flex-col gap-3">
        <ReviewText text={review.text} />
        <p className="text-sm text-muted-foreground">{i18next.t("agentReview:Approve it and your agent runs it when it asks again, within the next minutes")}</p>
        <Textarea value={comment} rows={2} placeholder={i18next.t("agentReview:Comment, shown to the agent")} onChange={(e) => setComment(e.target.value)} />
        <div className="grid grid-cols-2 gap-2">
          <Button variant="destructive" size="lg" loading={saving === "reject"} disabled={saving !== ""} onClick={() => decide(false)}>
            {i18next.t("command:Reject")}
          </Button>
          <Button size="lg" loading={saving === "approve"} disabled={saving !== ""} onClick={() => decide(true)}>
            {i18next.t("command:Approve")}
          </Button>
        </div>
      </CardContent>
    </Card>
  );
}

export default function AgentReviewListPage() {
  const [reviews, setReviews] = React.useState<CommandReview[] | null>(null);

  const refresh = React.useCallback(async() => {
    const res = await CommandBackend.getAgentReviews();
    if (res.status === "ok") {
      setReviews(res.data ?? []);
    } else {
      Setting.showMessage("error", res.msg);
    }
  }, []);

  React.useEffect(() => {
    refresh();
    const timer = window.setInterval(() => {
      if (document.visibilityState === "visible") {
        refresh();
      }
    }, refreshInterval);
    return () => window.clearInterval(timer);
  }, [refresh]);

  if (reviews === null) {
    return <Loading />;
  }

  const pending = reviews.filter((review) => review.status === "Pending");
  const done = reviews.filter((review) => review.status !== "Pending");

  return (
    <div className="mx-auto flex w-full max-w-2xl flex-col gap-4">
      <PageHeader
        title={i18next.t("general:Agent approvals")}
        description={i18next.t("general:Approve or reject what your AI agents want to do, which command rules hold for review")}
      />
      {pending.length === 0 ? (
        <Card>
          <CardContent className="py-8 text-center text-sm text-muted-foreground">
            {i18next.t("agentReview:Nothing waits for your approval. This page refreshes by itself, keep it open on your phone.")}
          </CardContent>
        </Card>
      ) : (
        pending.map((review) => <PendingReview key={review.name} review={review} onDone={refresh} />)
      )}
      {done.length > 0 ? (
        <div className="flex flex-col gap-2">
          <h2 className="text-sm font-medium text-muted-foreground">{i18next.t("agentReview:Earlier")}</h2>
          {done.map((review) => (
            <div key={review.name} className="flex items-center gap-3 rounded-md border px-3 py-2 text-xs">
              <CommandReviewStatusBadge status={review.status} />
              <code className="min-w-0 flex-1 truncate font-mono" title={review.text}>{review.text.split("\n")[0]}</code>
              <span className="shrink-0 text-muted-foreground">{Setting.getFormattedDate(review.createdTime)}</span>
            </div>
          ))}
        </div>
      ) : null}
    </div>
  );
}
