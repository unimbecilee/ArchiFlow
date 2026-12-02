"use client";

import { Logo } from "@/components/brand/logo";
import { ArchiFlowSidebarNav } from "./archiflow-sidebar-nav";
import { SidebarProfileCard } from "./sidebar-profile-card";

export function ArchiFlowSidebar() {
  return (
    <aside className="fixed inset-y-0 left-0 z-30 hidden w-64 shrink-0 flex-col border-r border-sidebar-border bg-sidebar text-sidebar-foreground lg:flex">
      <Logo tone="sidebar" className="px-5 pb-5 pt-5" subtitle="Espace documentaire" />

      <div className="flex-1 overflow-y-auto px-3 pb-4">
        <ArchiFlowSidebarNav indicatorId="desktop" />
      </div>

      <div className="border-t border-sidebar-border p-3">
        <SidebarProfileCard />
      </div>
    </aside>
  );
}
