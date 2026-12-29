"use client";

import * as React from "react";

import Link from "next/link";

import { toast } from "sonner";

import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Label } from "@/components/ui/label";
import { Spinner } from "@/components/ui/spinner";
import { Textarea } from "@/components/ui/textarea";
import { t } from "@/i18n";
import { api } from "@/lib/api";
import { setVisibleInterval } from "@/lib/polling";
import { isSpecialistRunActive, shortOPPLAN, specialistStatusLabel } from "@/lib/specialist";
import type { SpecialistStatus, SpecialistTaskView, Task, TaskConstraint, TaskScopeRow } from "@/lib/types";

export function SpecialistFollowUp({ taskId }: { taskId: string }) {
  const [task, setTask] = React.useState<Task | null>(null);
  const [status, setStatus] = React.useState<SpecialistStatus | null>(null);
  const [view, setView] = React.useState<SpecialistTaskView | null>(null);
  const [scope, setScope] = React.useState<TaskScopeRow[]>([]);
  const [constraints, setConstraints] = React.useState<TaskConstraint[]>([]);
  const [message, setMessage] = React.useState("");
  const [busy, setBusy] = React.useState(false);
  const [error, setError] = React.useState("");

  const load = React.useCallback(async () => {
    if (!taskId) return;
    try {
      const [nextTask, engine, run, scopeResp, constraintResp] = await Promise.all([
        api.task(taskId),
        api.specialistStatus(),
        api.taskSpecialist(taskId),
        api.taskScope(taskId).catch(() => ({ scope: [] as TaskScopeRow[] })),
        api.taskConstraints(taskId).catch(() => ({ constraints: [] as TaskConstraint[] })),
      ]);
      setTask(nextTask);
      setStatus(engine);
      setView(run);
      setScope(scopeResp.scope);
      setConstraints(constraintResp.constraints);
      setError("");
    } catch (e) {
      setError((e as Error).message);
    }
  }, [taskId]);

  React.useEffect(() => {
    void load();
    return setVisibleInterval(() => void load(), 4000);
  }, [load]);

  const configured = Boolean(status?.configured ?? view?.configured);
  const run = view?.run ?? null;
  const active = isSpecialistRunActive(run?.status);
  const opplan = shortOPPLAN(scope, constraints);
  const transcript = view?.transcript ?? [];

  const act = async (fn: () => Promise<unknown>, ok: string) => {
    setBusy(true);
    try {
      await fn();
      toast.success(ok);
      await load();
    } catch (e) {
      toast.error((e as Error).message);
    } finally {
      setBusy(false);
    }
  };

  return (
    <div className="flex flex-col gap-4" data-testid="specialist-follow-up">
      {error && (
        <Alert variant="destructive">
          <AlertTitle>{t("Could not load the specialist engine")}</AlertTitle>
          <AlertDescription>{error}</AlertDescription>
        </Alert>
      )}
      {!configured && (
        <Alert>
          <AlertTitle>{t("Specialist engine is not configured")}</AlertTitle>
          <AlertDescription>
            {t("Set the specialist engine URL in System Settings before starting a run.")}{" "}
            <Link href="/system/settings" className="underline">
              {t("System Settings")}
            </Link>
          </AlertDescription>
        </Alert>
      )}
      <Card>
        <CardHeader>
          <CardTitle className="text-base">{t("Specialist follow-up")}</CardTitle>
          <CardDescription>{task?.name || task?.description || t("Task #{id}", { id: taskId })}</CardDescription>
        </CardHeader>
        <CardContent className="flex flex-col gap-3 text-sm">
          <div className="flex flex-wrap items-center gap-2">
            <span className="text-muted-foreground">{t("Status")}</span>
            <Badge variant="outline">{run ? specialistStatusLabel(run.status) : t("No specialist run yet")}</Badge>
            {run?.engagement_name && (
              <code className="rounded bg-muted px-1.5 py-0.5 font-mono text-xs">{run.engagement_name}</code>
            )}
          </div>
          {run?.error && <p className="text-red-500 text-xs">{run.error}</p>}
          <div className="flex flex-wrap gap-2">
            <Button
              size="sm"
              variant="outline"
              disabled={!run || busy}
              onClick={() => void act(() => api.syncTaskSpecialist(taskId), t("Specialist run synced"))}
            >
              {busy ? <Spinner data-icon="inline-start" /> : null}
              {t("Sync now")}
            </Button>
            <Button
              size="sm"
              variant="outline"
              disabled={!active || busy}
              onClick={() => void act(() => api.cancelTaskSpecialist(taskId), t("Specialist engine cancelled"))}
            >
              {t("Cancel engagement")}
            </Button>
            <Button asChild size="sm" variant="ghost">
              <Link href={`/function/tasks/detail?id=${encodeURIComponent(taskId)}`}>{t("Back to task")}</Link>
            </Button>
          </div>
        </CardContent>
      </Card>

      <Card>
        <CardHeader>
          <CardTitle className="text-base">{t("Short OPPLAN")}</CardTitle>
          <CardDescription>
            {t(
              "Built from this task's operator-approved network scope. ICP and keyword entries are not network targets.",
            )}
          </CardDescription>
        </CardHeader>
        <CardContent className="grid grid-cols-1 gap-4 md:grid-cols-2">
          <div>
            <div className="mb-1 font-medium text-muted-foreground text-xs">{t("In scope")}</div>
            {opplan.inScope.length === 0 ? (
              <p className="text-muted-foreground text-sm">{t("No operator-approved network scope")}</p>
            ) : (
              <ul className="list-disc space-y-1 pl-4 text-sm">
                {opplan.inScope.map((item) => (
                  <li key={item}>{item}</li>
                ))}
              </ul>
            )}
          </div>
          <div>
            <div className="mb-1 font-medium text-muted-foreground text-xs">{t("Out of scope")}</div>
            {opplan.outOfScope.length === 0 ? (
              <p className="text-muted-foreground text-sm">{t("(none)")}</p>
            ) : (
              <ul className="list-disc space-y-1 pl-4 text-sm">
                {opplan.outOfScope.map((item) => (
                  <li key={item}>{item}</li>
                ))}
              </ul>
            )}
          </div>
          {opplan.skipped.length > 0 && (
            <p className="text-muted-foreground text-xs md:col-span-2">
              {t("Skipped non-network scope")}: {opplan.skipped.join(", ")}
            </p>
          )}
        </CardContent>
      </Card>

      <Card>
        <CardHeader>
          <CardTitle className="text-base">{t("Transcript")}</CardTitle>
        </CardHeader>
        <CardContent className="flex flex-col gap-3">
          {transcript.length === 0 ? (
            <p className="text-muted-foreground text-sm">{t("No transcript yet")}</p>
          ) : (
            <div className="flex max-h-[28rem] flex-col gap-2 overflow-auto">
              {transcript.map((entry) => (
                <div key={entry.id} className="rounded-md border px-3 py-2 text-sm">
                  <div className="mb-1 text-muted-foreground text-xs">{entry.role || t("Specialist engine")}</div>
                  <p className="whitespace-pre-wrap break-words">{entry.content || entry.summary}</p>
                </div>
              ))}
            </div>
          )}
          <div className="flex flex-col gap-2">
            <Label htmlFor="specialist-message">{t("Operator message")}</Label>
            <Textarea
              id="specialist-message"
              value={message}
              onChange={(e) => setMessage(e.target.value)}
              disabled={!configured || !active || busy}
              placeholder={t("Guide the specialist engine within the approved scope")}
            />
            <Button
              size="sm"
              className="self-start"
              disabled={!configured || !active || busy || !message.trim()}
              onClick={() =>
                void act(async () => {
                  await api.messageTaskSpecialist(taskId, message.trim());
                  setMessage("");
                }, t("Message sent to the specialist engine"))
              }
            >
              {t("Send message")}
            </Button>
          </div>
        </CardContent>
      </Card>
    </div>
  );
}
