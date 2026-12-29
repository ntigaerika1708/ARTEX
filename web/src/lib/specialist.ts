import { t } from "@/i18n";
import type { TaskConstraint, TaskScopeRow } from "@/lib/types";

const NETWORK_KINDS = new Set(["company", "root_domain", "subdomain", "ip", "cidr"]);

export function specialistStatusLabel(status: string): string {
  switch (status) {
    case "pending":
      return t("Pending");
    case "starting":
      return t("Starting");
    case "running":
      return t("Running");
    case "completed":
      return t("Completed");
    case "failed":
      return t("Failed");
    case "cancelled":
      return t("Cancelled");
    default:
      return status || t("Idle");
  }
}

export function isSpecialistRunActive(status: string | undefined): boolean {
  return status === "pending" || status === "starting" || status === "running";
}

export function scopeTargetLabel(row: TaskScopeRow): string {
  if (row.value) return row.value;
  if (row.domain) return row.domain;
  if (row.net) return row.net;
  if (row.company_name?.trim()) return row.company_name;
  if (row.company_id) return t("Company #{id}", { id: row.company_id });
  return "—";
}

export function shortOPPLAN(
  scope: TaskScopeRow[],
  constraints: TaskConstraint[],
): {
  inScope: string[];
  outOfScope: string[];
  skipped: string[];
} {
  const inScope: string[] = [];
  const skipped: string[] = [];
  for (const row of scope) {
    const label = `${row.kind}: ${scopeTargetLabel(row)}`;
    if (!NETWORK_KINDS.has(row.kind)) {
      skipped.push(label);
      continue;
    }
    if (!row.approved_by_operator) continue;
    inScope.push(label);
  }
  const outOfScope = constraints.filter((c) => c.kind === "deny").map((c) => c.text);
  return { inScope, outOfScope, skipped };
}

export function isImportedFinding(source: string | undefined): boolean {
  return Boolean(source && source !== "artex");
}
