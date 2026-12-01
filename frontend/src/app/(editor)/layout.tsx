"use client";

import { useEffect } from "react";
import { useRouter } from "next/navigation";
import { Skeleton } from "@/components/ui/skeleton";
import { useAuthStore } from "@/store/auth-store";

/** Mise en page plein écran, sans menu : réservée à l'éditeur de documents. */
export default function EditorLayout({ children }: { children: React.ReactNode }) {
  const router = useRouter();
  const { isAuthenticated, checkAuth, isInitializing } = useAuthStore();

  useEffect(() => {
    checkAuth();
  }, [checkAuth]);

  useEffect(() => {
    if (!isInitializing && !isAuthenticated) router.push("/login");
  }, [isAuthenticated, isInitializing, router]);

  if (isInitializing || !isAuthenticated) {
    return (
      <div className="flex h-[100dvh] items-center justify-center p-8">
        <Skeleton className="h-8 w-64" />
      </div>
    );
  }
  return <div className="flex h-[100dvh] flex-col bg-background">{children}</div>;
}
