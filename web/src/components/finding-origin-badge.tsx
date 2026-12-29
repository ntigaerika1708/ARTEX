"use client";

import { Badge } from "@/components/ui/badge";
import { t } from "@/i18n";
import { isImportedFinding } from "@/lib/specialist";

export function FindingOriginBadge({ source }: { source?: string }) {
  if (!isImportedFinding(source)) return null;
  const label = source === "decepticon" ? t("Imported from Decepticon") : t("Imported finding");
  return (
    <Badge
      variant="outline"
      className="shrink-0"
      title={t("Imported findings stay pending until AegisStrike verifies them")}
    >
      {label}
    </Badge>
  );
}
