"use client";

import { useEffect } from "react";
import { useRouter } from "next/navigation";
import { useAuthStore } from "@/store/auth-store";
import { ListSkeleton } from "@/components/layout/list-skeleton";

export default function AdminLayout({
  children,
}: {
  children: React.ReactNode;
}) {
  const router = useRouter();
  const { user, isInitializing } = useAuthStore();
  const isAdmin =
    user?.role === "admin" || user?.capabilities?.admin_panel === true;

  useEffect(() => {
    if (isInitializing) return;
    if (!isAdmin) router.replace("/");
  }, [isAdmin, isInitializing, router]);

  if (isInitializing || !isAdmin) {
    return <ListSkeleton rows={6} />;
  }

  return children;
}
