"use client";

import * as React from "react";

import Link from "next/link";
import { useSearchParams } from "next/navigation";

import { ArrowLeftIcon } from "lucide-react";

import { SpecialistFollowUp } from "@/components/specialist-follow-up";
import { Button } from "@/components/ui/button";
import { SidebarTrigger } from "@/components/ui/sidebar";
import { t } from "@/i18n";

function SpecialistFollowUpInner() {
  const searchParams = useSearchParams();
  const id = searchParams.get("id") ?? "";
  return (
    <div className="flex flex-1 flex-col gap-0">
      <header className="sticky top-0 z-10 flex items-center gap-2 border-b bg-background/95 px-4 py-2.5 backdrop-blur lg:px-6">
        <SidebarTrigger className="-ml-1" />
        <Button asChild variant="ghost" size="icon" className="size-7">
          <Link href={id ? `/function/tasks/detail?id=${encodeURIComponent(id)}` : "/function/tasks"}>
            <ArrowLeftIcon />
          </Link>
        </Button>
        <h1 className="min-w-0 flex-1 truncate font-semibold text-sm">{t("Specialist follow-up")}</h1>
      </header>
      <div className="flex-1 p-4 lg:p-6">
        {id ? (
          <SpecialistFollowUp taskId={id} />
        ) : (
          <p className="text-muted-foreground text-sm">{t("Task not found")}</p>
        )}
      </div>
    </div>
  );
}

export default function SpecialistFollowUpPage() {
  return (
    <React.Suspense fallback={null}>
      <SpecialistFollowUpInner />
    </React.Suspense>
  );
}
