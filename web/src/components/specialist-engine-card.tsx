"use client";

import * as React from "react";

import Link from "next/link";

import { RadioTowerIcon } from "lucide-react";
import { toast } from "sonner";

import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Spinner } from "@/components/ui/spinner";
import { t } from "@/i18n";
import { api } from "@/lib/api";
import { setVisibleInterval } from "@/lib/polling";
import { isSpecialistRunActive, specialistStatusLabel } from "@/lib/specialist";
import type { SpecialistStatus, SpecialistTaskView, Task } from "@/lib/types";

export function SpecialistEngineCard({ task }: { task: Task }) {
  const [status, setStatus] = React.useState<SpecialistStatus | null>(null);
  const [view, setView] = React.useState<SpecialistTaskView | null>(null);
  const [authorization, setAuthorization] = React.useState("");
  const [busy, setBusy] = React.useState(false);
  const [error, setError] = React.useState("");

  const load = React.useCallback(async () => {
    try {
      const [engine, run] = await Promise.all([api.specialistStatus(), api.taskSpecialist(task.id)]);
      setStatus(engine);
      setView(run);
      setError("");
    } catch (e) {
      setError((e as Error).message);
    }
  }, [task.id]);

  React.useEffect(() => {
    void load();
    return setVisibleInterval(() => void load(), 5000);
  }, [load]);

  const configured = Boolean(status?.configured ?? view?.configured);
  const run = view?.run ?? null;
  const active = isSpecialistRunActive(run?.status);
  const turbo = Boolean(task.turbo ?? view?.turbo);

  const start = async () => {
    if (!authorization.trim()) {
      toast.error(t("Authorization reference is required"));
      return;
    }
    setBusy(true);
    try {
      const next = await api.startTaskSpecialist(task.id, authorization.trim());
      setView(next);
      toast.success(t("Specialist engine started"));
      await load();
    } catch (e) {
      toast.error((e as Error).message);
    } finally {
      setBusy(false);
    }
  };

  return (
    <Card data-testid="specialist-engine-card">
      <CardHeader>
        <CardTitle className="flex items-center gap-2 text-base">
          <RadioTowerIcon className="size-4 text-primary" /> {t("Specialist engine")}
        </CardTitle>
        <CardDescription>
          {t(
            "Optional Decepticon engine for this engagement, run as a separate service. AegisStrike keeps scope, evidence and approvals. Imported findings stay pending until AegisStrike verifies them.",
          )}
        </CardDescription>
      </CardHeader>
      <CardContent className="flex flex-col gap-3">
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
        {configured && status && !status.reachable && (
          <Alert>
            <AlertTitle>{t("Specialist engine is unreachable")}</AlertTitle>
            <AlertDescription>{status.error || t("The configured specialist engine did not answer.")}</AlertDescription>
          </Alert>
        )}
        {turbo && (
          <p className="text-muted-foreground text-xs">
            {t("Turbo does not start the specialist engine and does not approve that start.")}
          </p>
        )}
        <div className="flex flex-wrap items-center gap-2 text-sm">
          <span className="text-muted-foreground">{t("Status")}</span>
          <Badge variant="outline">{run ? specialistStatusLabel(run.status) : t("No specialist run yet")}</Badge>
          {run?.engagement_name && (
            <code className="rounded bg-muted px-1.5 py-0.5 font-mono text-xs">{run.engagement_name}</code>
          )}
        </div>
        {run?.error && <p className="text-red-500 text-xs">{run.error}</p>}
        {!active && (
          <div className="flex flex-col gap-2">
            <Label htmlFor="specialist-authorization">{t("Authorization reference")}</Label>
            <Input
              id="specialist-authorization"
              value={authorization}
              onChange={(e) => setAuthorization(e.target.value)}
              placeholder={t("Authorization reference")}
              disabled={!configured || busy}
              autoComplete="off"
            />
            <p className="text-muted-foreground text-xs">
              {t("Starting requires operator-approved network scope and an authorization reference.")}
            </p>
          </div>
        )}
        <div className="flex flex-wrap gap-2">
          {!active && (
            <Button size="sm" disabled={!configured || busy} onClick={() => void start()}>
              {busy ? <Spinner data-icon="inline-start" /> : null}
              {t("Start specialist engine")}
            </Button>
          )}
          <Button asChild size="sm" variant="outline">
            <Link href={`/function/tasks/specialist?id=${encodeURIComponent(task.id)}`}>{t("Open follow-up")}</Link>
          </Button>
        </div>
      </CardContent>
    </Card>
  );
}
