"use client";

import * as React from "react";

import Link from "next/link";

import { CpuIcon, RadioTowerIcon, RefreshCwIcon, ShieldCheckIcon } from "lucide-react";

import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { APP_CONFIG } from "@/config/app-config";
import { t } from "@/i18n";
import { api } from "@/lib/api";
import type { SpecialistStatus, Stats } from "@/lib/types";

// Service names are deployment identifiers, so they are shown as they appear in Compose and in the release archive.
const NATIVE_SERVICES = ["artex", "artex-runner", "artex-worker", "artex-egress-proxy"];

interface EnginesState {
  loaded: boolean;
  version: string;
  stats: Stats | null;
  decepticon: SpecialistStatus | null;
  decepticonError: string;
}

const INITIAL: EnginesState = { loaded: false, version: "", stats: null, decepticon: null, decepticonError: "" };

function Row({ label, children }: { label: string; children: React.ReactNode }) {
  return (
    <div className="flex flex-wrap items-center gap-x-3 gap-y-1 text-sm">
      <span className="w-24 shrink-0 text-muted-foreground">{label}</span>
      <span className="flex min-w-0 flex-1 flex-wrap items-center gap-1.5">{children}</span>
    </div>
  );
}

function nativeStatus(state: EnginesState): { label: string; ok: boolean } {
  if (!state.stats) return { label: t("Unreachable"), ok: false };
  if (!state.stats.llm_configured) return { label: t("No LLM profile configured"), ok: false };
  return { label: t("Running"), ok: true };
}

function decepticonStatus(state: EnginesState): { label: string; ok: boolean } {
  const probe = state.decepticon;
  if (!probe) return { label: t("Unreachable"), ok: false };
  if (!probe.configured) return { label: t("Not configured"), ok: false };
  if (!probe.reachable) return { label: t("Unreachable"), ok: false };
  return { label: t("Reachable"), ok: true };
}

export default function EnginesPage() {
  const [state, setState] = React.useState<EnginesState>(INITIAL);
  const [busy, setBusy] = React.useState(false);

  const load = React.useCallback(async () => {
    setBusy(true);
    const [health, stats, decepticon] = await Promise.allSettled([api.health(), api.stats(), api.specialistStatus()]);
    setState({
      loaded: true,
      version: health.status === "fulfilled" ? (health.value.version ?? "") : "",
      stats: stats.status === "fulfilled" ? stats.value : null,
      decepticon: decepticon.status === "fulfilled" ? decepticon.value : null,
      decepticonError: decepticon.status === "rejected" ? (decepticon.reason as Error).message : "",
    });
    setBusy(false);
  }, []);

  React.useEffect(() => {
    void load();
  }, [load]);

  const native = nativeStatus(state);
  const decepticon = decepticonStatus(state);
  const probeError = state.decepticonError || (state.decepticon?.configured ? state.decepticon.error : "");

  return (
    <div className="flex flex-1 flex-col gap-4 md:gap-6" data-testid="engines-page">
      <div className="flex flex-wrap items-start justify-between gap-3">
        <div>
          <h1 className="font-semibold text-xl tracking-tight">{t("Engines")}</h1>
          <p className="font-medium text-sm">{APP_CONFIG.tagline}</p>
          <p className="max-w-3xl text-muted-foreground text-sm">
            {t(
              "AegisStrike drives each engine as a service and keeps scope, evidence and approvals in one place. Engine databases stay separate.",
            )}
          </p>
        </div>
        <Button variant="outline" size="sm" disabled={busy} onClick={() => void load()}>
          <RefreshCwIcon data-icon="inline-start" />
          {t("Refresh")}
        </Button>
      </div>

      <div className="grid gap-4 md:gap-6 lg:grid-cols-2">
        <Card data-testid="engine-native">
          <CardHeader>
            <CardTitle className="flex flex-wrap items-center gap-2 text-base">
              <CpuIcon className="size-4 text-primary" /> {t("Native engine")}
              <Badge variant="secondary">{t("Built-in service")}</Badge>
            </CardTitle>
            <CardDescription>
              {t(
                "The built-in planner and workers. Commands run in the runner, worker and egress-proxy services, and data stays in the console's PostgreSQL database.",
              )}
            </CardDescription>
          </CardHeader>
          <CardContent className="flex flex-col gap-2">
            <Row label={t("Status")}>
              {state.loaded ? <Badge variant={native.ok ? "default" : "outline"}>{native.label}</Badge> : "…"}
            </Row>
            <Row label={t("Services")}>
              {NATIVE_SERVICES.map((name) => (
                <code key={name} className="rounded bg-muted px-1.5 py-0.5 font-mono text-xs">
                  {name}
                </code>
              ))}
            </Row>
            <Row label={t("Database")}>{t("PostgreSQL of the console")}</Row>
            {state.version && <Row label={t("Version")}>{state.version}</Row>}
          </CardContent>
        </Card>

        <Card data-testid="engine-decepticon">
          <CardHeader>
            <CardTitle className="flex flex-wrap items-center gap-2 text-base">
              <RadioTowerIcon className="size-4 text-primary" /> {t("Decepticon engine")}
              <Badge variant="secondary">{t("External service")}</Badge>
            </CardTitle>
            <CardDescription>
              {t(
                "A Decepticon deployment that you run separately. AegisStrike reaches it over its API and never opens its databases or its sandbox.",
              )}
            </CardDescription>
          </CardHeader>
          <CardContent className="flex flex-col gap-2">
            <Row label={t("Status")}>
              {state.loaded ? <Badge variant={decepticon.ok ? "default" : "outline"}>{decepticon.label}</Badge> : "…"}
            </Row>
            {state.decepticon?.url && (
              <Row label="API">
                <code className="break-all rounded bg-muted px-1.5 py-0.5 font-mono text-xs">
                  {state.decepticon.url}
                </code>
              </Row>
            )}
            <Row label={t("Database")}>{t("Its own PostgreSQL and Neo4j")}</Row>
            {probeError && <p className="text-muted-foreground text-xs">{probeError}</p>}
            <div>
              <Button asChild size="sm" variant="outline">
                <Link href="/system/settings">{t("Connection settings")}</Link>
              </Button>
            </div>
          </CardContent>
        </Card>
      </div>

      <Card data-testid="engine-rules">
        <CardHeader>
          <CardTitle className="flex items-center gap-2 text-base">
            <ShieldCheckIcon className="size-4 text-primary" /> {t("What AegisStrike enforces")}
          </CardTitle>
        </CardHeader>
        <CardContent>
          <ul className="list-disc space-y-1.5 pl-5 text-sm">
            <li>
              {t(
                "The Decepticon engine starts only with operator-approved network scope and an authorization reference.",
              )}
            </li>
            <li>{t("Starting and cancelling a Decepticon run are operator actions. Turbo does neither.")}</li>
            <li>{t("Findings imported from the Decepticon engine stay pending until AegisStrike verifies them.")}</li>
            <li>{t("The Decepticon token is stored encrypted and never shown again.")}</li>
          </ul>
        </CardContent>
      </Card>
    </div>
  );
}
