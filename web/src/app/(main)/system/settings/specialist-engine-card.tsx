"use client";

import * as React from "react";

import { toast } from "sonner";

import { Alert, AlertDescription } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { t } from "@/i18n";
import { api } from "@/lib/api";
import type { Settings, SpecialistStatus } from "@/lib/types";

function probeLabel(probe: SpecialistStatus): string {
  if (!probe.configured) return t("Specialist engine is not configured");
  if (probe.reachable) return t("Specialist engine is reachable");
  return probe.error ?? t("Specialist engine is unreachable");
}

export function SpecialistEngineSettingsCard() {
  const [saved, setSaved] = React.useState<Settings | null>(null);
  const [url, setURL] = React.useState("");
  const [token, setToken] = React.useState<string | undefined>();
  const [busy, setBusy] = React.useState(false);
  const [testing, setTesting] = React.useState(false);
  const [error, setError] = React.useState("");
  const [probe, setProbe] = React.useState<SpecialistStatus | null>(null);

  const apply = React.useCallback((settings: Settings) => {
    setSaved(settings);
    setURL(settings.decepticon_url ?? "");
    setToken(undefined);
    setError("");
  }, []);

  const load = React.useCallback(() => {
    setBusy(true);
    api
      .settings()
      .then(apply)
      .catch((e: Error) => setError(e.message))
      .finally(() => setBusy(false));
  }, [apply]);

  React.useEffect(load, [load]);

  const dirty = saved !== null && (url !== (saved.decepticon_url ?? "") || token !== undefined);

  const save = async () => {
    setBusy(true);
    setError("");
    try {
      const patch: Partial<Settings> = { decepticon_url: url };
      if (token !== undefined) patch.decepticon_token = token;
      const next = await api.setSettings(patch);
      apply(next);
      toast.success(t("Saved"));
    } catch (e) {
      setError((e as Error).message);
    } finally {
      setBusy(false);
    }
  };

  const test = async () => {
    setTesting(true);
    setError("");
    try {
      const result = await api.specialistStatus();
      setProbe(result);
      if (!result.configured) {
        toast.error(t("Specialist engine is not configured"));
        return;
      }
      if (!result.reachable) {
        toast.error(t("Connection failed: {error}", { error: result.error || t("Unreachable") }));
        return;
      }
      toast.success(t("Connection succeeded"));
    } catch (e) {
      setError((e as Error).message);
    } finally {
      setTesting(false);
    }
  };

  return (
    <Card data-testid="specialist-engine-settings">
      <CardHeader>
        <CardTitle>{t("Specialist engine")}</CardTitle>
        <CardDescription>
          {t(
            "Connection to the Decepticon engine, which runs as its own service. Leave the URL empty to keep the engine off. The token is stored encrypted and never shown again.",
          )}
        </CardDescription>
      </CardHeader>
      <CardContent className="space-y-3">
        {error && (
          <Alert variant="destructive">
            <AlertDescription>{error}</AlertDescription>
          </Alert>
        )}
        {saved && !saved.decepticon_url && (
          <p className="text-muted-foreground text-sm">{t("Specialist engine is not configured")}</p>
        )}
        <Label htmlFor="decepticon-url">{t("URL")}</Label>
        <Input
          id="decepticon-url"
          type="url"
          value={url}
          placeholder="http://127.0.0.1:2024"
          disabled={!saved || busy}
          autoComplete="off"
          spellCheck={false}
          onChange={(e) => setURL(e.target.value)}
        />
        <Label htmlFor="decepticon-token">{t("Token")}</Label>
        <div className="flex gap-2">
          <Input
            id="decepticon-token"
            type="password"
            autoComplete="new-password"
            value={token ?? ""}
            placeholder={token === undefined && saved?.decepticon_token_set ? t("Configured") : ""}
            disabled={!saved || busy}
            onChange={(e) => setToken(e.target.value)}
          />
          <Button variant="outline" disabled={!saved || busy} onClick={() => setToken("")}>
            {t("Clear")}
          </Button>
        </div>
        <p className="text-muted-foreground text-xs">{t("Leave the token blank to keep the current value.")}</p>
        {probe && <p className="text-muted-foreground text-xs">{probeLabel(probe)}</p>}
        <div className="flex flex-wrap gap-2">
          <Button disabled={!saved || busy || !dirty} onClick={() => void save()}>
            {t("Save")}
          </Button>
          <Button variant="outline" disabled={!saved || busy || testing || dirty} onClick={() => void test()}>
            {t("Test connection")}
          </Button>
        </div>
      </CardContent>
    </Card>
  );
}
